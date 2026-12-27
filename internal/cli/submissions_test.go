package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thedavidweng/canvas-cli/internal/canvas"
	"github.com/thedavidweng/canvas-cli/internal/config"
	"github.com/thedavidweng/canvas-cli/internal/safety"
	"github.com/thedavidweng/canvas-cli/internal/testutil"
)

func TestSubmissionsCmd_HasGetSubcommand(t *testing.T) {
	cmd := NewSubmissionsCmd()
	found := false
	for _, sub := range cmd.Commands() {
		if sub.Name() == "get" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected 'get' subcommand")
	}
}

func TestSubmissionsGet_ReturnsSubmission(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1/assignments/10/submissions/self", 200, map[string]any{
		"id":             "500",
		"user_id":        "self",
		"assignment_id":  "10",
		"workflow_state": "submitted",
		"submitted_at":   "2026-01-15T12:00:00Z",
		"late":           false,
		"missing":        false,
	})

	cfg := &config.ResolvedConfig{
		BaseURL: mock.URL(),
		Token:   "test-token",
		Profile: "default",
	}

	var buf bytes.Buffer
	cmd := newSubmissionsGetCmd()
	cmd.SetContext(WithConfig(context.Background(), cfg))
	cmd.SetOut(&buf)
	_ = cmd.Flags().Set("course", "1")
	_ = cmd.Flags().Set("assignment", "10")
	_ = cmd.Flags().Set("user", "self")

	err := cmd.RunE(cmd, nil)
	if err != nil {
		t.Fatalf("submissions get failed: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "submitted") {
		t.Errorf("expected 'submitted' in output, got: %s", output)
	}

	last := mock.LastRequest()
	if last.Path != "/api/v1/courses/1/assignments/10/submissions/self" {
		t.Errorf("expected request to /api/v1/courses/1/assignments/10/submissions/self, got %s", last.Path)
	}
}

func TestSubmissionsGet_JSONMode(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1/assignments/10/submissions/self", 200, map[string]any{
		"id":             "500",
		"user_id":        "self",
		"assignment_id":  "10",
		"workflow_state": "submitted",
		"submitted_at":   "2026-01-15T12:00:00Z",
		"late":           false,
		"missing":        false,
	})

	cfg := &config.ResolvedConfig{
		BaseURL: mock.URL(),
		Token:   "test-token",
		Profile: "default",
	}

	var buf bytes.Buffer
	cmd := newSubmissionsGetCmd()
	cmd.SetContext(WithConfig(context.Background(), cfg))
	cmd.SetOut(&buf)
	_ = cmd.Flags().Set("course", "1")
	_ = cmd.Flags().Set("assignment", "10")
	_ = cmd.Flags().Set("user", "self")
	_ = cmd.Flags().Set("json", "true")

	err := cmd.RunE(cmd, nil)
	if err != nil {
		t.Fatalf("submissions get --json failed: %v", err)
	}

	var env canvas.Envelope
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
		t.Fatalf("failed to parse JSON envelope: %v", err)
	}
	if !env.OK {
		t.Error("expected ok:true")
	}

	dataJSON, _ := json.Marshal(env.Data)
	var sub canvas.Submission
	if err := json.Unmarshal(dataJSON, &sub); err != nil {
		t.Fatalf("data is not Submission: %v", err)
	}
	if sub.ID != "500" {
		t.Errorf("expected submission ID '500', got %q", sub.ID)
	}
	if sub.WorkflowState != "submitted" {
		t.Errorf("expected workflow_state 'submitted', got %q", sub.WorkflowState)
	}
}

func TestSubmissionsGet_SpecificUser(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1/assignments/10/submissions/42", 200, map[string]any{
		"id":             "501",
		"user_id":        "42",
		"assignment_id":  "10",
		"workflow_state": "graded",
	})

	cfg := &config.ResolvedConfig{
		BaseURL: mock.URL(),
		Token:   "test-token",
		Profile: "default",
	}

	var buf bytes.Buffer
	cmd := newSubmissionsGetCmd()
	cmd.SetContext(WithConfig(context.Background(), cfg))
	cmd.SetOut(&buf)
	_ = cmd.Flags().Set("course", "1")
	_ = cmd.Flags().Set("assignment", "10")
	_ = cmd.Flags().Set("user", "42")

	err := cmd.RunE(cmd, nil)
	if err != nil {
		t.Fatalf("submissions get failed: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "graded") {
		t.Errorf("expected 'graded' in output, got: %s", output)
	}

	last := mock.LastRequest()
	if last.Path != "/api/v1/courses/1/assignments/10/submissions/42" {
		t.Errorf("expected request to /api/v1/courses/1/assignments/10/submissions/42, got %s", last.Path)
	}
}

func TestSubmissionsList_ReturnsSubmissionsJSON(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1/assignments/10/submissions", 200, []map[string]any{
		{
			"id": "500", "user_id": "42", "assignment_id": "10",
			"workflow_state": "submitted",
			"user":           map[string]any{"id": "42", "name": "Alice Smith", "sortable_name": "Smith, Alice"},
		},
		{
			"id": "501", "user_id": "43", "assignment_id": "10",
			"workflow_state": "graded",
			"user":           map[string]any{"id": "43", "name": "Bob Jones", "sortable_name": "Jones, Bob"},
		},
	})

	cfg := &config.ResolvedConfig{BaseURL: mock.URL(), Token: "tok", Profile: "default"}
	var buf bytes.Buffer
	cmd := newSubmissionsListCmd()
	cmd.SetContext(WithConfig(context.Background(), cfg))
	cmd.SetOut(&buf)
	_ = cmd.Flags().Set("course", "1")
	_ = cmd.Flags().Set("assignment", "10")
	_ = cmd.Flags().Set("json", "true")

	err := cmd.RunE(cmd, nil)
	if err != nil {
		t.Fatalf("list --json failed: %v", err)
	}

	var env canvas.Envelope
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
		t.Fatalf("JSON parse: %v", err)
	}
	if !env.OK {
		t.Error("expected ok:true")
	}

	dataJSON, _ := json.Marshal(env.Data)
	var subs []canvas.Submission
	if err := json.Unmarshal(dataJSON, &subs); err != nil {
		t.Fatalf("data is not []Submission: %v", err)
	}
	if len(subs) != 2 {
		t.Fatalf("expected 2 submissions, got %d", len(subs))
	}
	if subs[0].User == nil || subs[0].User.Name != "Alice Smith" {
		t.Errorf("expected user 'Alice Smith', got %v", subs[0].User)
	}
	if subs[1].User == nil || subs[1].User.Name != "Bob Jones" {
		t.Errorf("expected user 'Bob Jones', got %v", subs[1].User)
	}

	last := mock.LastRequest()
	if last.Path != "/api/v1/courses/1/assignments/10/submissions" {
		t.Errorf("expected path /api/v1/courses/1/assignments/10/submissions, got %s", last.Path)
	}
}

func TestSubmissionsDownload_DownloadsFiles(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1/assignments/10/submissions", 200, []map[string]any{
		{
			"id": "500", "user_id": "42", "assignment_id": "10",
			"workflow_state": "submitted",
			"user":           map[string]any{"id": "42", "name": "Alice Smith", "sortable_name": "Smith, Alice"},
			"attachments": []map[string]any{
				{"id": "101", "filename": "essay.pdf", "url": mock.URL() + "/files/101/download", "size": 11},
			},
		},
		{
			"id": "501", "user_id": "43", "assignment_id": "10",
			"workflow_state": "submitted",
			"user":           map[string]any{"id": "43", "name": "Bob Jones", "sortable_name": "Jones, Bob"},
			"attachments": []map[string]any{
				{"id": "102", "filename": "report.docx", "url": mock.URL() + "/files/102/download", "size": 12},
			},
		},
	})
	mock.On("GET", "/files/101/download", 200, []byte("hello world"))
	mock.On("GET", "/files/102/download", 200, []byte("report data"))

	outDir := t.TempDir()
	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)

	result, err := DownloadSubmissions(context.Background(), client, "1", "10", outDir, DownloadOptions{})
	if err != nil {
		t.Fatalf("DownloadSubmissions: %v", err)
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

	// Verify deterministic path: <assignment-id>/<sortable-name>_<user-id>/<submission-id>_<filename>
	path1 := filepath.Join(outDir, "10", "Smith, Alice_42", "500_essay.pdf")
	content, err := os.ReadFile(path1)
	if err != nil {
		t.Fatalf("read %s: %v", path1, err)
	}
	if string(content) != "hello world" {
		t.Errorf("file1 content = %q, want %q", content, "hello world")
	}

	path2 := filepath.Join(outDir, "10", "Jones, Bob_43", "501_report.docx")
	content2, err := os.ReadFile(path2)
	if err != nil {
		t.Fatalf("read %s: %v", path2, err)
	}
	if string(content2) != "report data" {
		t.Errorf("file2 content = %q, want %q", content2, "report data")
	}

	// Verify manifest.json
	manifestPath := filepath.Join(outDir, "10", "manifest.json")
	manifestData, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read manifest.json: %v", err)
	}
	var entries []ManifestEntry
	if err := json.Unmarshal(manifestData, &entries); err != nil {
		t.Fatalf("parse manifest.json: %v", err)
	}
	if len(entries) != 2 {
		t.Errorf("manifest.json has %d entries, want 2", len(entries))
	}
	if entries[0].DownloadStatus != "ok" {
		t.Errorf("entry[0].DownloadStatus = %q, want %q", entries[0].DownloadStatus, "ok")
	}

	// Verify manifest.ndjson
	ndjsonPath := filepath.Join(outDir, "10", "manifest.ndjson")
	ndjsonData, err := os.ReadFile(ndjsonPath)
	if err != nil {
		t.Fatalf("read manifest.ndjson: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(ndjsonData)), "\n")
	if len(lines) != 2 {
		t.Errorf("manifest.ndjson has %d lines, want 2", len(lines))
	}

	// Verify manifest path in result
	if result.ManifestPath != manifestPath {
		t.Errorf("ManifestPath = %q, want %q", result.ManifestPath, manifestPath)
	}
}

func TestSubmissionsDownload_NoOverwrite(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1/assignments/10/submissions", 200, []map[string]any{
		{
			"id": "500", "user_id": "42", "assignment_id": "10",
			"workflow_state": "submitted",
			"user":           map[string]any{"id": "42", "name": "Alice Smith", "sortable_name": "Smith, Alice"},
			"attachments": []map[string]any{
				{"id": "101", "filename": "essay.pdf", "url": mock.URL() + "/files/101/download", "size": 11},
			},
		},
	})
	mock.On("GET", "/files/101/download", 200, []byte("new content"))

	outDir := t.TempDir()

	// Pre-create the file with different content
	dirPath := filepath.Join(outDir, "10", "Smith, Alice_42")
	_ = os.MkdirAll(dirPath, 0o755)
	existingPath := filepath.Join(dirPath, "500_essay.pdf")
	_ = os.WriteFile(existingPath, []byte("original content"), 0o644)

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)

	result, err := DownloadSubmissions(context.Background(), client, "1", "10", outDir, DownloadOptions{NoOverwrite: true})
	if err != nil {
		t.Fatalf("DownloadSubmissions: %v", err)
	}

	// File should not be overwritten
	content, _ := os.ReadFile(existingPath)
	if string(content) != "original content" {
		t.Errorf("file was overwritten: got %q, want %q", content, "original content")
	}

	// Result should count skipped as downloaded
	if result.Downloaded != 1 {
		t.Errorf("Downloaded = %d, want 1 (skipped)", result.Downloaded)
	}
	if result.Failed != 0 {
		t.Errorf("Failed = %d, want 0", result.Failed)
	}

	// Manifest should show skipped status
	manifestPath := filepath.Join(outDir, "10", "manifest.json")
	manifestData, _ := os.ReadFile(manifestPath)
	var entries []ManifestEntry
	_ = json.Unmarshal(manifestData, &entries)
	if len(entries) != 1 {
		t.Fatalf("manifest has %d entries, want 1", len(entries))
	}
	if entries[0].DownloadStatus != "skipped" {
		t.Errorf("entry status = %q, want %q", entries[0].DownloadStatus, "skipped")
	}
}

func TestSubmissionsDownload_PartialFailure(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1/assignments/10/submissions", 200, []map[string]any{
		{
			"id": "500", "user_id": "42", "assignment_id": "10",
			"workflow_state": "submitted",
			"user":           map[string]any{"id": "42", "name": "Alice Smith", "sortable_name": "Smith, Alice"},
			"attachments": []map[string]any{
				{"id": "101", "filename": "essay.pdf", "url": mock.URL() + "/files/101/download", "size": 11},
			},
		},
		{
			"id": "501", "user_id": "43", "assignment_id": "10",
			"workflow_state": "submitted",
			"user":           map[string]any{"id": "43", "name": "Bob Jones", "sortable_name": "Jones, Bob"},
			"attachments": []map[string]any{
				{"id": "102", "filename": "report.docx", "url": mock.URL() + "/files/102/download", "size": 12},
			},
		},
	})
	mock.On("GET", "/files/101/download", 200, []byte("hello world"))
	mock.On("GET", "/files/102/download", 500, map[string]any{"error": "server error"})

	outDir := t.TempDir()
	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)

	result, err := DownloadSubmissions(context.Background(), client, "1", "10", outDir, DownloadOptions{})
	if err == nil {
		t.Fatal("expected error for partial failure, got nil")
	}

	pfErr, ok := err.(*PartialFailureError)
	if !ok {
		t.Fatalf("expected PartialFailureError, got %T: %v", err, err)
	}
	if pfErr.ExitCode() != 8 {
		t.Errorf("ExitCode() = %d, want 8", pfErr.ExitCode())
	}

	if result == nil {
		t.Fatal("result should not be nil")
	}
	if result.Total != 2 {
		t.Errorf("Total = %d, want 2", result.Total)
	}
	if result.Downloaded != 1 {
		t.Errorf("Downloaded = %d, want 1", result.Downloaded)
	}
	if result.Failed != 1 {
		t.Errorf("Failed = %d, want 1", result.Failed)
	}

	// Verify successful file was downloaded
	path1 := filepath.Join(outDir, "10", "Smith, Alice_42", "500_essay.pdf")
	content, err := os.ReadFile(path1)
	if err != nil {
		t.Fatalf("read successful download: %v", err)
	}
	if string(content) != "hello world" {
		t.Errorf("successful file content = %q, want %q", content, "hello world")
	}

	failedPath := filepath.Join(outDir, "10", "Jones, Bob_43", "501_report.docx")
	if _, statErr := os.Stat(failedPath); !os.IsNotExist(statErr) {
		t.Errorf("failed download should not leave a file at %s", failedPath)
	}

	// Manifest should have both entries with different statuses
	manifestPath := filepath.Join(outDir, "10", "manifest.json")
	manifestData, _ := os.ReadFile(manifestPath)
	var entries []ManifestEntry
	_ = json.Unmarshal(manifestData, &entries)
	if len(entries) != 2 {
		t.Fatalf("manifest has %d entries, want 2", len(entries))
	}

	var okCount, errCount int
	for _, e := range entries {
		switch e.DownloadStatus {
		case "ok":
			okCount++
		case "error":
			errCount++
		}
	}
	if okCount != 1 {
		t.Errorf("manifest ok entries = %d, want 1", okCount)
	}
	if errCount != 1 {
		t.Errorf("manifest error entries = %d, want 1", errCount)
	}
}

func TestSubmissionsDownload_FailedDownloadPreservesExistingFile(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1/assignments/10/submissions", 200, []map[string]any{
		{
			"id": "501", "user_id": "43", "assignment_id": "10",
			"workflow_state": "submitted",
			"user":           map[string]any{"id": "43", "name": "Bob Jones", "sortable_name": "Jones, Bob"},
			"attachments": []map[string]any{
				{"id": "102", "filename": "report.docx", "url": mock.URL() + "/files/102/download", "size": 12},
			},
		},
	})
	mock.On("GET", "/files/102/download", 500, map[string]any{"error": "server error"})

	outDir := t.TempDir()
	existingPath := filepath.Join(outDir, "10", "Jones, Bob_43", "501_report.docx")
	if err := os.MkdirAll(filepath.Dir(existingPath), 0o755); err != nil {
		t.Fatalf("create existing directory: %v", err)
	}
	if err := os.WriteFile(existingPath, []byte("original"), 0o644); err != nil {
		t.Fatalf("write existing file: %v", err)
	}

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	_, err := DownloadSubmissions(context.Background(), client, "1", "10", outDir, DownloadOptions{})
	if err == nil {
		t.Fatal("expected download error")
	}

	content, readErr := os.ReadFile(existingPath)
	if readErr != nil {
		t.Fatalf("existing file was removed: %v", readErr)
	}
	if string(content) != "original" {
		t.Errorf("existing file content = %q, want %q", content, "original")
	}
	if runtime.GOOS != "windows" {
		info, statErr := os.Stat(existingPath)
		if statErr != nil {
			t.Fatalf("stat existing file: %v", statErr)
		}
		if got := info.Mode().Perm(); got != 0o644 {
			t.Errorf("existing file mode = %o, want %o", got, 0o644)
		}
	}
}

func TestDownloadAttachment_LongFilename(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("data"))
	}))
	t.Cleanup(server.Close)

	filename := strings.Repeat("a", 240) + ".txt"
	att := &canvas.Attachment{ID: "100", Filename: filename, URL: server.URL + "/file"}
	localPath := filepath.Join(t.TempDir(), "500_"+filename)
	if err := downloadAttachment(context.Background(), canvas.NewClient(server.URL, "tok", "dev", 0, 0), att, localPath); err != nil {
		t.Fatalf("downloadAttachment with long filename: %v", err)
	}
	content, err := os.ReadFile(localPath)
	if err != nil {
		t.Fatalf("read downloaded file: %v", err)
	}
	if string(content) != "data" {
		t.Errorf("content = %q, want %q", content, "data")
	}
}

func TestDownloadAttachment_FileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix permission bits")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("data"))
	}))
	t.Cleanup(server.Close)

	att := &canvas.Attachment{ID: "100", Filename: "essay.txt", URL: server.URL + "/file"}
	localPath := filepath.Join(t.TempDir(), "500_essay.txt")
	if err := downloadAttachment(context.Background(), canvas.NewClient(server.URL, "tok", "dev", 0, 0), att, localPath); err != nil {
		t.Fatalf("downloadAttachment: %v", err)
	}
	info, err := os.Stat(localPath)
	if err != nil {
		t.Fatalf("stat downloaded file: %v", err)
	}
	probePath := filepath.Join(t.TempDir(), "probe")
	probe, err := os.OpenFile(probePath, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		t.Fatalf("create permission probe: %v", err)
	}
	if err := probe.Close(); err != nil {
		t.Fatalf("close permission probe: %v", err)
	}
	probeInfo, err := os.Stat(probePath)
	if err != nil {
		t.Fatalf("stat permission probe: %v", err)
	}
	if got, want := info.Mode().Perm(), probeInfo.Mode().Perm(); got != want {
		t.Errorf("file mode = %o, want %o", got, want)
	}

	if err := os.Chmod(localPath, 0o600); err != nil {
		t.Fatalf("chmod first download: %v", err)
	}
	if err := downloadAttachment(context.Background(), canvas.NewClient(server.URL, "tok", "dev", 0, 0), att, localPath); err != nil {
		t.Fatalf("replace existing download: %v", err)
	}
	info, err = os.Stat(localPath)
	if err != nil {
		t.Fatalf("stat replacement: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("replacement mode = %o, want %o", got, 0o600)
	}
}

func TestSubmissionsDownload_Concurrency(t *testing.T) {
	tests := []struct {
		name        string
		concurrency int
		wantMax     int32
	}{
		{name: "default", concurrency: 0, wantMax: 4},
		{name: "explicit", concurrency: 3, wantMax: 3},
		{name: "upper clamp", concurrency: 99, wantMax: 8},
		{name: "lower clamp", concurrency: -2, wantMax: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server, maxActive := newSubmissionDownloadServer(t, 10, 30*time.Millisecond, tt.wantMax)
			client := canvas.NewClient(server.URL, "tok", "dev", 0, 0)

			result, err := DownloadSubmissions(context.Background(), client, "1", "10", t.TempDir(), DownloadOptions{Concurrency: tt.concurrency})
			if err != nil {
				t.Fatalf("DownloadSubmissions: %v", err)
			}
			if result.Total != 10 || result.Downloaded != 10 {
				t.Fatalf("got total/downloaded %d/%d, want 10/10", result.Total, result.Downloaded)
			}
			if got := maxActive(); got != tt.wantMax {
				t.Errorf("max concurrent downloads = %d, want %d", got, tt.wantMax)
			}
		})
	}
}

func TestSubmissionsDownload_CollidingAttachmentsSerialized(t *testing.T) {
	tests := []struct {
		name         string
		noOverwrite  bool
		wantContent  string
		wantStatuses []string
	}{
		{name: "overwrite keeps later attachment", noOverwrite: false, wantContent: "second", wantStatuses: []string{"ok", "ok"}},
		{name: "no-overwrite skips later attachment", noOverwrite: true, wantContent: "first", wantStatuses: []string{"ok", "skipped"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/courses/1/assignments/10/submissions":
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode([]map[string]any{
						{
							"id": "500", "user_id": "42", "assignment_id": "10",
							"workflow_state": "submitted",
							"user":           map[string]any{"id": "42", "name": "Alice Smith", "sortable_name": "Smith, Alice"},
							"attachments": []map[string]any{
								{"id": "100", "filename": "essay.txt", "url": fmt.Sprintf("http://%s/files/100/download", r.Host), "size": 5},
								{"id": "101", "filename": "essay.txt", "url": fmt.Sprintf("http://%s/files/101/download", r.Host), "size": 6},
							},
						},
					})
				case "/files/100/download":
					time.Sleep(50 * time.Millisecond)
					_, _ = w.Write([]byte("first"))
				case "/files/101/download":
					_, _ = w.Write([]byte("second"))
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(server.Close)
			client := canvas.NewClient(server.URL, "tok", "dev", 0, 0)
			outDir := t.TempDir()

			_, err := DownloadSubmissions(context.Background(), client, "1", "10", outDir, DownloadOptions{NoOverwrite: tt.noOverwrite, Concurrency: 2})
			if err != nil {
				t.Fatalf("DownloadSubmissions: %v", err)
			}

			content, err := os.ReadFile(filepath.Join(outDir, "10", "Smith, Alice_42", "500_essay.txt"))
			if err != nil {
				t.Fatalf("read downloaded file: %v", err)
			}
			if string(content) != tt.wantContent {
				t.Errorf("downloaded content = %q, want %q", content, tt.wantContent)
			}

			manifestData, err := os.ReadFile(filepath.Join(outDir, "10", "manifest.json"))
			if err != nil {
				t.Fatalf("read manifest.json: %v", err)
			}
			var entries []ManifestEntry
			if err := json.Unmarshal(manifestData, &entries); err != nil {
				t.Fatalf("parse manifest.json: %v", err)
			}
			if len(entries) != len(tt.wantStatuses) {
				t.Fatalf("manifest has %d entries, want %d", len(entries), len(tt.wantStatuses))
			}
			for i, wantStatus := range tt.wantStatuses {
				if entries[i].DownloadStatus != wantStatus {
					t.Errorf("entry[%d].DownloadStatus = %q, want %q", i, entries[i].DownloadStatus, wantStatus)
				}
			}
		})
	}
}

func TestSubmissionsDownload_AbsoluteURLRetries(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/courses/1/assignments/10/submissions":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id": "500", "user_id": "42", "assignment_id": "10",
					"workflow_state": "submitted",
					"user":           map[string]any{"id": "42", "name": "Alice Smith", "sortable_name": "Smith, Alice"},
					"attachments": []map[string]any{
						{"id": "100", "filename": "essay.txt", "url": fmt.Sprintf("http://%s/files/100/download", r.Host), "size": 5},
					},
				},
			})
		case "/files/100/download":
			if attempts.Add(1) == 1 {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			_, _ = w.Write([]byte("first"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	client := canvas.NewClient(server.URL, "tok", "dev", 0, 1)

	result, err := DownloadSubmissions(context.Background(), client, "1", "10", t.TempDir(), DownloadOptions{})
	if err != nil {
		t.Fatalf("DownloadSubmissions: %v", err)
	}
	if result.Downloaded != 1 {
		t.Errorf("Downloaded = %d, want 1", result.Downloaded)
	}
	if got := attempts.Load(); got != 2 {
		t.Errorf("download attempts = %d, want 2", got)
	}
}

func TestSubmissionsDownload_ManifestOrderDeterministic(t *testing.T) {
	server, _ := newSubmissionDownloadServer(t, 6, 5*time.Millisecond, 0)
	client := canvas.NewClient(server.URL, "tok", "dev", 0, 0)
	outDir := t.TempDir()

	_, err := DownloadSubmissions(context.Background(), client, "1", "10", outDir, DownloadOptions{Concurrency: 6})
	if err != nil {
		t.Fatalf("DownloadSubmissions: %v", err)
	}

	manifestData, err := os.ReadFile(filepath.Join(outDir, "10", "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest.json: %v", err)
	}
	var entries []ManifestEntry
	if err := json.Unmarshal(manifestData, &entries); err != nil {
		t.Fatalf("parse manifest.json: %v", err)
	}
	if len(entries) != 6 {
		t.Fatalf("manifest has %d entries, want 6", len(entries))
	}
	for i, entry := range entries {
		wantID := fmt.Sprintf("%03d", 100+i)
		if entry.AttachmentID != wantID {
			t.Errorf("entry[%d].AttachmentID = %q, want %q", i, entry.AttachmentID, wantID)
		}
	}
}

func BenchmarkDownloadSubmissions(b *testing.B) {
	for _, concurrency := range []int{1, 4} {
		b.Run(fmt.Sprintf("concurrency%d", concurrency), func(b *testing.B) {
			server, _ := newSubmissionDownloadServer(b, 12, 2*time.Millisecond, 0)
			client := canvas.NewClient(server.URL, "tok", "dev", 0, 0)
			outDir := b.TempDir()

			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := DownloadSubmissions(context.Background(), client, "1", "10", outDir, DownloadOptions{Concurrency: concurrency}); err != nil {
					b.Fatalf("DownloadSubmissions: %v", err)
				}
			}
		})
	}
}

func newSubmissionDownloadServer(tb testing.TB, attachmentCount int, delay time.Duration, barrier int32) (server *httptest.Server, maxActiveFunc func() int32) {
	tb.Helper()
	var active, maxActive atomic.Int32
	gate := make(chan struct{})
	var releaseOnce sync.Once
	release := func() {
		releaseOnce.Do(func() { close(gate) })
	}
	arrivals := make(chan struct{}, attachmentCount)
	if barrier <= 0 {
		release()
	} else {
		go func() {
			for i := int32(0); i < barrier; i++ {
				<-arrivals
			}
			release()
		}()
		go func() {
			time.Sleep(2 * time.Second)
			release()
		}()
	}

	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/courses/1/assignments/10/submissions" {
			submissions := make([]map[string]any, 0, attachmentCount)
			for i := 0; i < attachmentCount; i++ {
				userID := fmt.Sprintf("%d", 40+i)
				attachmentID := fmt.Sprintf("%03d", 100+i)
				submissions = append(submissions, map[string]any{
					"id":             fmt.Sprintf("%03d", 500+i),
					"user_id":        userID,
					"assignment_id":  "10",
					"workflow_state": "submitted",
					"user": map[string]any{
						"id":            userID,
						"name":          fmt.Sprintf("User %d", i),
						"sortable_name": fmt.Sprintf("User, %d", i),
					},
					"attachments": []map[string]any{
						{
							"id":       attachmentID,
							"filename": fmt.Sprintf("file%d.txt", i),
							"url":      fmt.Sprintf("http://%s/files/%s/download", r.Host, attachmentID),
							"size":     4,
						},
					},
				})
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(submissions)
			return
		}

		if strings.HasPrefix(r.URL.Path, "/files/") {
			current := active.Add(1)
			for {
				maxSeen := maxActive.Load()
				if current <= maxSeen || maxActive.CompareAndSwap(maxSeen, current) {
					break
				}
			}
			if barrier > 0 {
				arrivals <- struct{}{}
				<-gate
			}
			time.Sleep(delay)
			active.Add(-1)
			_, _ = w.Write([]byte("data"))
			return
		}

		http.NotFound(w, r)
	}))
	tb.Cleanup(server.Close)

	maxActiveFunc = maxActive.Load
	return server, maxActiveFunc
}

// --- PartialFailureError.Error() ---

// --- submissions list human mode ---

// --- submissions comment ---

func TestSubmissionsComment_DryRunShowsPreview(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	cfg := &config.ResolvedConfig{
		BaseURL: mock.URL(),
		Token:   "test-token",
		Profile: "default",
	}

	var buf bytes.Buffer
	cmd := newSubmissionsCommentCmd()
	cmd.SetContext(WithConfig(context.Background(), cfg))
	cmd.SetOut(&buf)
	_ = cmd.Flags().Set("course", "1")
	_ = cmd.Flags().Set("assignment", "10")
	_ = cmd.Flags().Set("user", "42")
	_ = cmd.Flags().Set("comment", "Good work!")
	_ = cmd.Flags().Set("dry-run", "true")

	err := cmd.RunE(cmd, nil)
	if err != nil {
		t.Fatalf("submissions comment --dry-run failed: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "PUT") {
		t.Errorf("expected 'PUT' in dry-run output, got: %s", output)
	}
	if !strings.Contains(output, "/api/v1/courses/1/assignments/10/submissions/42") {
		t.Errorf("expected endpoint path in dry-run output, got: %s", output)
	}
	if !strings.Contains(output, "Good work!") {
		t.Errorf("expected comment text in dry-run output, got: %s", output)
	}
	if mock.RequestCount() != 0 {
		t.Errorf("dry-run should not make HTTP requests, got %d", mock.RequestCount())
	}
}

func TestSubmissionsComment_ConfirmSendsPUT(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("PUT", "/api/v1/courses/1/assignments/10/submissions/42", 200, map[string]any{
		"id":             "500",
		"user_id":        "42",
		"assignment_id":  "10",
		"workflow_state": "submitted",
	})

	cfg := &config.ResolvedConfig{
		BaseURL:      mock.URL(),
		Token:        "test-token",
		Profile:      "default",
		AuditEnabled: true,
		AuditPath:    filepath.Join(t.TempDir(), "audit.jsonl"),
	}

	var buf bytes.Buffer
	cmd := newSubmissionsCommentCmd()
	cmd.SetContext(WithConfig(context.Background(), cfg))
	cmd.SetOut(&buf)
	_ = cmd.Flags().Set("course", "1")
	_ = cmd.Flags().Set("assignment", "10")
	_ = cmd.Flags().Set("user", "42")
	_ = cmd.Flags().Set("comment", "Good work!")
	_ = cmd.Flags().Set("confirm", "true")

	err := cmd.RunE(cmd, nil)
	if err != nil {
		t.Fatalf("submissions comment --confirm failed: %v", err)
	}

	last := mock.LastRequest()
	if last.Method != "PUT" {
		t.Errorf("expected PUT method, got %s", last.Method)
	}
	if last.Path != "/api/v1/courses/1/assignments/10/submissions/42" {
		t.Errorf("expected path /api/v1/courses/1/assignments/10/submissions/42, got %s", last.Path)
	}
	if !strings.Contains(last.Body, "Good work!") {
		t.Errorf("expected comment in request body, got: %s", last.Body)
	}

	output := buf.String()
	if !strings.Contains(output, "Comment added") {
		t.Errorf("expected success message in output, got: %s", output)
	}
}

func TestMutationRun_InputErrorJSONExit(t *testing.T) {
	cfg := &config.ResolvedConfig{
		BaseURL: "https://example.test",
		Token:   "test-token",
		Profile: "default",
	}
	spec := &MutationSpec{
		Command: "files.upload",
		Level:   safety.LowRiskWrite,
		Method:  "POST",
		Path:    "/api/v1/courses/1/files",
		Confirm: true,
	}

	var buf bytes.Buffer
	err := Run(context.Background(), cfg, &buf, true, spec, func(context.Context, *canvas.Client) (any, int, error) {
		return nil, 0, &mutationInputError{err: fmt.Errorf("read file missing.txt: no such file")}
	}, nil)
	if err == nil {
		t.Fatal("expected a nonzero-exit error after writing the JSON envelope")
	}
	ec, ok := err.(interface{ ExitCode() int })
	if !ok || ec.ExitCode() == 0 {
		t.Fatalf("expected nonzero ExitCode error, got %T %v", err, err)
	}
	var env map[string]any
	if jsonErr := json.Unmarshal(buf.Bytes(), &env); jsonErr != nil {
		t.Fatalf("expected error envelope, got %q: %v", buf.String(), jsonErr)
	}
	if env["ok"] != false {
		t.Errorf("expected ok:false envelope, got %v", env["ok"])
	}
}

func TestSubmissionsComment_JSONMode(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("PUT", "/api/v1/courses/1/assignments/10/submissions/42", 200, map[string]any{
		"id":             "500",
		"user_id":        "42",
		"assignment_id":  "10",
		"workflow_state": "submitted",
	})

	cfg := &config.ResolvedConfig{
		BaseURL:      mock.URL(),
		Token:        "test-token",
		Profile:      "default",
		AuditEnabled: true,
		AuditPath:    filepath.Join(t.TempDir(), "audit.jsonl"),
	}

	var buf bytes.Buffer
	cmd := newSubmissionsCommentCmd()
	cmd.SetContext(WithConfig(context.Background(), cfg))
	cmd.SetOut(&buf)
	_ = cmd.Flags().Set("course", "1")
	_ = cmd.Flags().Set("assignment", "10")
	_ = cmd.Flags().Set("user", "42")
	_ = cmd.Flags().Set("comment", "Good work!")
	_ = cmd.Flags().Set("confirm", "true")
	_ = cmd.Flags().Set("json", "true")

	err := cmd.RunE(cmd, nil)
	if err != nil {
		t.Fatalf("submissions comment --json failed: %v", err)
	}

	var env canvas.Envelope
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
		t.Fatalf("failed to parse JSON: %v", err)
	}
	if !env.OK {
		t.Error("expected ok:true")
	}
}

// --- submissions download (CLI command level) ---

func TestSubmissionsDownloadCmd_JSONMode(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1/assignments/10/submissions", 200, []map[string]any{
		{
			"id": "500", "user_id": "42", "assignment_id": "10",
			"workflow_state": "submitted",
			"user":           map[string]any{"id": "42", "name": "Alice Smith", "sortable_name": "Smith, Alice"},
			"attachments": []map[string]any{
				{"id": "101", "filename": "essay.pdf", "url": mock.URL() + "/files/101/download", "size": 11},
			},
		},
	})
	mock.On("GET", "/files/101/download", 200, []byte("essay content"))

	outDir := t.TempDir()

	cfg := &config.ResolvedConfig{
		BaseURL: mock.URL(),
		Token:   "test-token",
		Profile: "default",
	}

	var buf bytes.Buffer
	cmd := newSubmissionsDownloadCmd()
	cmd.SetContext(WithConfig(context.Background(), cfg))
	cmd.SetOut(&buf)
	_ = cmd.Flags().Set("course", "1")
	_ = cmd.Flags().Set("assignment", "10")
	_ = cmd.Flags().Set("out", outDir)
	_ = cmd.Flags().Set("json", "true")

	err := cmd.RunE(cmd, nil)
	if err != nil {
		t.Fatalf("submissions download --json failed: %v", err)
	}

	var env canvas.Envelope
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
		t.Fatalf("failed to parse JSON: %v", err)
	}
	if !env.OK {
		t.Error("expected ok:true")
	}
}
