package canvas

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDownloadCourseFiles_Success(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/courses/42/files":
			_ = json.NewEncoder(w).Encode([]File{
				{ID: "101", Filename: "a.txt", DisplayName: "a.txt", Size: 5, ContentType: "text/plain"},
				{ID: "102", Filename: "b.txt", DisplayName: "b.txt", Size: 5, ContentType: "text/plain"},
			})
		case "/api/v1/files/101":
			fmt.Fprintf(w, `{"id":"101","url":"%s/raw/101","size":5}`, srv.URL)
		case "/api/v1/files/102":
			fmt.Fprintf(w, `{"id":"102","url":"%s/raw/102","size":5}`, srv.URL)
		case "/raw/101":
			_, _ = w.Write([]byte("hello"))
		case "/raw/102":
			_, _ = w.Write([]byte("world"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)

	tmpDir := t.TempDir()
	result, err := DownloadCourseFiles(context.Background(), c, DownloadCourseFilesOptions{
		CourseID: "42",
		OutDir:   tmpDir,
	})
	if err != nil {
		t.Fatalf("DownloadCourseFiles() error: %v", err)
	}

	if result.Total != 2 {
		t.Errorf("Total = %d, want 2", result.Total)
	}
	if result.Downloaded != 2 {
		t.Errorf("Downloaded = %d, want 2", result.Downloaded)
	}
	if result.Failed != 0 {
		t.Errorf("Failed = %d, want 0", result.Failed)
	}

	// Verify files were written.
	for _, name := range []string{"a.txt", "b.txt"} {
		data, err := os.ReadFile(filepath.Join(tmpDir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if len(data) != 5 {
			t.Errorf("%s content length = %d, want 5", name, len(data))
		}
	}

	// Verify manifest.json.
	manifestData, err := os.ReadFile(filepath.Join(tmpDir, "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest.json: %v", err)
	}
	var entries []FileManifestEntry
	if err := json.Unmarshal(manifestData, &entries); err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}
	if len(entries) != 2 {
		t.Errorf("manifest entries = %d, want 2", len(entries))
	}
	if entries[0].DownloadStatus != "ok" {
		t.Errorf("entries[0].DownloadStatus = %q, want ok", entries[0].DownloadStatus)
	}

	// Verify manifest.ndjson.
	ndjsonData, err := os.ReadFile(filepath.Join(tmpDir, "manifest.ndjson"))
	if err != nil {
		t.Fatalf("read manifest.ndjson: %v", err)
	}
	if len(ndjsonData) == 0 {
		t.Error("manifest.ndjson should not be empty")
	}

	if result.ManifestPath != filepath.Join(tmpDir, "manifest.json") {
		t.Errorf("ManifestPath = %q, want %q", result.ManifestPath, filepath.Join(tmpDir, "manifest.json"))
	}
}

func TestDownloadCourseFiles_NoOverwrite_SkipsExisting(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/courses/42/files":
			_ = json.NewEncoder(w).Encode([]File{
				{ID: "101", Filename: "a.txt", DisplayName: "a.txt", Size: 5, ContentType: "text/plain"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)

	tmpDir := t.TempDir()
	// Pre-create the file so it should be skipped.
	existingPath := filepath.Join(tmpDir, "a.txt")
	if err := os.WriteFile(existingPath, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := DownloadCourseFiles(context.Background(), c, DownloadCourseFilesOptions{
		CourseID:    "42",
		OutDir:      tmpDir,
		NoOverwrite: true,
	})
	if err != nil {
		t.Fatalf("DownloadCourseFiles() error: %v", err)
	}

	if result.Downloaded != 1 {
		t.Errorf("Downloaded = %d, want 1 (skipped counts as downloaded)", result.Downloaded)
	}
	if result.Failed != 0 {
		t.Errorf("Failed = %d, want 0", result.Failed)
	}
	if len(result.Entries) != 1 {
		t.Fatalf("Entries = %d, want 1", len(result.Entries))
	}
	if result.Entries[0].DownloadStatus != "skipped" {
		t.Errorf("DownloadStatus = %q, want skipped", result.Entries[0].DownloadStatus)
	}

	// File should not have been overwritten.
	data, _ := os.ReadFile(existingPath)
	if string(data) != "old" {
		t.Errorf("file was overwritten, content = %q, want %q", string(data), "old")
	}
}

func TestDownloadCourseFiles_DownloadError(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/courses/42/files":
			_ = json.NewEncoder(w).Encode([]File{
				{ID: "101", Filename: "a.txt", DisplayName: "a.txt", Size: 5, ContentType: "text/plain"},
			})
		case "/api/v1/files/101":
			fmt.Fprintf(w, `{"id":"101","url":"%s/raw/101","size":5}`, srv.URL)
		case "/raw/101":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"download failed"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)

	tmpDir := t.TempDir()
	result, err := DownloadCourseFiles(context.Background(), c, DownloadCourseFilesOptions{
		CourseID: "42",
		OutDir:   tmpDir,
	})
	if err != nil {
		t.Fatalf("DownloadCourseFiles() error: %v", err)
	}

	if result.Failed != 1 {
		t.Errorf("Failed = %d, want 1", result.Failed)
	}
	if result.Downloaded != 0 {
		t.Errorf("Downloaded = %d, want 0", result.Downloaded)
	}
	if len(result.Entries) != 1 {
		t.Fatalf("Entries = %d, want 1", len(result.Entries))
	}
	if result.Entries[0].DownloadStatus != "error" {
		t.Errorf("DownloadStatus = %q, want error", result.Entries[0].DownloadStatus)
	}
	if result.Entries[0].Error == "" {
		t.Error("Error should not be empty")
	}
}

func TestDownloadCourseFiles_ListError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"server error"}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)

	tmpDir := t.TempDir()
	_, err := DownloadCourseFiles(context.Background(), c, DownloadCourseFilesOptions{
		CourseID: "42",
		OutDir:   tmpDir,
	})
	if err == nil {
		t.Fatal("expected error for list failure, got nil")
	}
}

func TestDownloadCourseFiles_EmptyFileList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]File{})
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)

	tmpDir := t.TempDir()
	result, err := DownloadCourseFiles(context.Background(), c, DownloadCourseFilesOptions{
		CourseID: "42",
		OutDir:   tmpDir,
	})
	if err != nil {
		t.Fatalf("DownloadCourseFiles() error: %v", err)
	}

	if result.Total != 0 {
		t.Errorf("Total = %d, want 0", result.Total)
	}
	if result.Downloaded != 0 {
		t.Errorf("Downloaded = %d, want 0", result.Downloaded)
	}
}

func TestDownloadCourseFiles_PathTraversalSanitized(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/courses/42/files":
			_ = json.NewEncoder(w).Encode([]File{
				{ID: "101", Filename: "../../.bashrc", DisplayName: "evil", Size: 5, ContentType: "text/plain"},
				{ID: "102", Filename: "/etc/passwd", DisplayName: "absolute", Size: 5, ContentType: "text/plain"},
			})
		case "/api/v1/files/101":
			fmt.Fprintf(w, `{"id":"101","url":"%s/raw/101","size":5}`, srv.URL)
		case "/api/v1/files/102":
			fmt.Fprintf(w, `{"id":"102","url":"%s/raw/102","size":5}`, srv.URL)
		case "/raw/101":
			_, _ = w.Write([]byte("hello"))
		case "/raw/102":
			_, _ = w.Write([]byte("world"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)

	tmpDir := t.TempDir()
	result, err := DownloadCourseFiles(context.Background(), c, DownloadCourseFilesOptions{
		CourseID: "42",
		OutDir:   tmpDir,
	})
	if err != nil {
		t.Fatalf("DownloadCourseFiles() error: %v", err)
	}

	if result.Downloaded != 2 {
		t.Fatalf("Downloaded = %d, want 2", result.Downloaded)
	}

	// Files should be written inside tmpDir with sanitized names, not outside.
	for _, name := range []string{".bashrc", "passwd"} {
		path := filepath.Join(tmpDir, name)
		if _, err := os.Stat(path); err != nil {
			t.Errorf("expected sanitized file %s to exist: %v", path, err)
		}
	}

	// Verify no file was created outside tmpDir.
	outsidePath := filepath.Join(filepath.Dir(tmpDir), ".bashrc")
	if _, err := os.Stat(outsidePath); err == nil {
		t.Errorf("traversal file should not exist at %s", outsidePath)
	}
}

func TestDownloadCourseFiles_DirectURL_SkipsMetadata(t *testing.T) {
	var srv *httptest.Server
	metadataHits := make(map[string]bool)
	var mu sync.Mutex
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/courses/42/files":
			_ = json.NewEncoder(w).Encode([]File{
				{ID: "101", Filename: "a.txt", Size: 5, URL: srv.URL + "/raw/101"},
				{ID: "102", Filename: "b.txt", Size: 5, URL: srv.URL + "/raw/102"},
			})
		case "/api/v1/files/101", "/api/v1/files/102":
			mu.Lock()
			metadataHits[r.URL.Path] = true
			mu.Unlock()
			fmt.Fprintf(w, `{"url":"%s/raw/x"}`, srv.URL)
		case "/raw/101", "/raw/102":
			_, _ = w.Write([]byte("hello"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)
	result, err := DownloadCourseFiles(context.Background(), c, DownloadCourseFilesOptions{
		CourseID: "42",
		OutDir:   t.TempDir(),
	})
	if err != nil {
		t.Fatalf("DownloadCourseFiles() error: %v", err)
	}
	if result.Downloaded != 2 {
		t.Errorf("Downloaded = %d, want 2", result.Downloaded)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(metadataHits) != 0 {
		t.Errorf("metadata endpoints hit %v, want none", metadataHits)
	}
}

func TestDownloadCourseFiles_FallbackWhenURLEmpty(t *testing.T) {
	var srv *httptest.Server
	metadataHit := false
	var mu sync.Mutex
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/courses/42/files":
			_ = json.NewEncoder(w).Encode([]File{
				{ID: "101", Filename: "a.txt", Size: 5},
			})
		case "/api/v1/files/101":
			mu.Lock()
			metadataHit = true
			mu.Unlock()
			fmt.Fprintf(w, `{"id":"101","url":"%s/raw/101"}`, srv.URL)
		case "/raw/101":
			_, _ = w.Write([]byte("hello"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)
	result, err := DownloadCourseFiles(context.Background(), c, DownloadCourseFilesOptions{
		CourseID: "42",
		OutDir:   t.TempDir(),
	})
	if err != nil {
		t.Fatalf("DownloadCourseFiles() error: %v", err)
	}
	if result.Downloaded != 1 {
		t.Errorf("Downloaded = %d, want 1", result.Downloaded)
	}
	mu.Lock()
	defer mu.Unlock()
	if !metadataHit {
		t.Error("metadata endpoint not hit, want fallback for empty URL")
	}
}

func TestDownloadCourseFiles_Concurrency(t *testing.T) {
	var srv *httptest.Server
	var inFlight, maxInFlight int64
	var mu sync.Mutex
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/courses/42/files":
			var files []File
			for i := 0; i < 8; i++ {
				files = append(files, File{
					ID:       fmt.Sprintf("%d", i),
					Filename: fmt.Sprintf("f%d.txt", i),
					URL:      srv.URL + "/raw/" + fmt.Sprintf("%d", i),
				})
			}
			_ = json.NewEncoder(w).Encode(files)
		default:
			if !hasPrefix(r.URL.Path, "/raw/") {
				http.NotFound(w, r)
				return
			}
			mu.Lock()
			inFlight++
			if inFlight > maxInFlight {
				maxInFlight = inFlight
			}
			mu.Unlock()
			time.Sleep(20 * time.Millisecond)
			_, _ = w.Write([]byte("x"))
			mu.Lock()
			inFlight--
			mu.Unlock()
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)
	result, err := DownloadCourseFiles(context.Background(), c, DownloadCourseFilesOptions{
		CourseID:    "42",
		OutDir:      t.TempDir(),
		Concurrency: 3,
	})
	if err != nil {
		t.Fatalf("DownloadCourseFiles() error: %v", err)
	}
	if result.Downloaded != 8 {
		t.Errorf("Downloaded = %d, want 8", result.Downloaded)
	}
	for i, e := range result.Entries {
		want := fmt.Sprintf("f%d.txt", i)
		if e.Filename != want {
			t.Errorf("entries[%d].Filename = %q, want %q (deterministic order)", i, e.Filename, want)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if maxInFlight > 3 {
		t.Errorf("maxInFlight = %d, want <= 3", maxInFlight)
	}
	if maxInFlight < 2 {
		t.Errorf("maxInFlight = %d, want concurrency > 1", maxInFlight)
	}
}

func hasPrefix(s, prefix string) bool {
	return len(s) >= len(prefix) && s[:len(prefix)] == prefix
}

func BenchmarkDownloadCourseFiles(b *testing.B) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/courses/42/files" {
			var files []File
			for i := 0; i < 50; i++ {
				files = append(files, File{
					ID:       fmt.Sprintf("%d", i),
					Filename: fmt.Sprintf("f%d.txt", i),
					URL:      srv.URL + "/raw/" + fmt.Sprintf("%d", i),
				})
			}
			_ = json.NewEncoder(w).Encode(files)
			return
		}
		time.Sleep(time.Millisecond)
		_, _ = w.Write([]byte("0123456789"))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		outDir := b.TempDir()
		if _, err := DownloadCourseFiles(context.Background(), c, DownloadCourseFilesOptions{
			CourseID: "42",
			OutDir:   outDir,
		}); err != nil {
			b.Fatalf("DownloadCourseFiles() error: %v", err)
		}
	}
}

func TestDownloadCourseFiles_SameNameFilesDoNotRace(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/courses/42/files":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]File{
				{ID: "1", Filename: "notes.txt", URL: srv.URL + "/raw/1"},
				{ID: "2", Filename: "notes.txt", URL: srv.URL + "/raw/2"},
			})
		case "/raw/1":
			time.Sleep(50 * time.Millisecond)
			_, _ = w.Write([]byte("ABCDEFGH"))
		case "/raw/2":
			_, _ = w.Write([]byte("xy"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)

	t.Run("no-overwrite keeps the first file", func(t *testing.T) {
		dir := t.TempDir()
		result, err := DownloadCourseFiles(context.Background(), c, DownloadCourseFilesOptions{
			CourseID: "42", OutDir: dir, NoOverwrite: true, Concurrency: 4,
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := result.Entries[1].DownloadStatus; got != "skipped" {
			t.Fatalf("second same-name entry status = %q, want skipped", got)
		}
		data, _ := os.ReadFile(filepath.Join(dir, "notes.txt"))
		if string(data) != "ABCDEFGH" {
			t.Fatalf("content = %q, want ABCDEFGH", data)
		}
	})

	t.Run("overwrite writes entries in listing order", func(t *testing.T) {
		dir := t.TempDir()
		if _, err := DownloadCourseFiles(context.Background(), c, DownloadCourseFilesOptions{
			CourseID: "42", OutDir: dir, Concurrency: 4,
		}); err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(filepath.Join(dir, "notes.txt"))
		if string(data) != "xy" {
			t.Fatalf("content = %q, want xy (last entry, not interleaved)", data)
		}
	})
}

func TestDownloadURL_SameHostRetries(t *testing.T) {
	var calls int
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 1)

	var buf strings.Builder
	if err := DownloadURL(context.Background(), c, srv.URL+"/files/1/download?verifier=x", &buf); err != nil {
		t.Fatalf("DownloadURL: %v", err)
	}
	if buf.String() != "ok" || calls != 2 {
		t.Fatalf("body=%q calls=%d, want ok after one retry", buf.String(), calls)
	}
}
