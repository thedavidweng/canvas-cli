package canvas

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// DownloadCourseFilesOptions controls a bulk course-files download.
type DownloadCourseFilesOptions struct {
	CourseID    string
	OutDir      string
	NoOverwrite bool
	Concurrency int
}

// FileManifestEntry represents a single file entry in the download manifest.
type FileManifestEntry struct {
	FileID         string `json:"file_id"`
	Filename       string `json:"filename"`
	DisplayName    string `json:"display_name"`
	ContentType    string `json:"content_type"`
	Size           int64  `json:"size"`
	LocalPath      string `json:"local_path"`
	DownloadStatus string `json:"download_status"`
	Error          string `json:"error,omitempty"`
}

// FileDownloadResult holds the outcome of a course files download operation.
type FileDownloadResult struct {
	Total        int                 `json:"total"`
	Downloaded   int                 `json:"downloaded"`
	Failed       int                 `json:"failed"`
	Entries      []FileManifestEntry `json:"-"`
	ManifestPath string              `json:"manifest_path"`
}

// DownloadCourseFiles lists all files for a course, downloads each one into
// outDir, and writes manifest.json + manifest.ndjson alongside them. Files
// that already exist are skipped when noOverwrite is true. Downloads run
// concurrently (default 4 workers, clamped to [1, 8]) and skip the file
// metadata RTT when the listing already carries a download URL.
func DownloadCourseFiles(ctx context.Context, client *Client, opts DownloadCourseFilesOptions) (*FileDownloadResult, error) {
	files, _, err := ListFiles(ctx, client, opts.CourseID, nil)
	if err != nil {
		return nil, fmt.Errorf("list files for course %s: %w", opts.CourseID, err)
	}

	conc := opts.Concurrency
	if conc <= 0 {
		conc = 4
	}
	if conc > 8 {
		conc = 8
	}
	if conc < 1 {
		conc = 1
	}

	entries := make([]FileManifestEntry, len(files))
	result := &FileDownloadResult{Total: len(files), Entries: entries}

	if err := os.MkdirAll(opts.OutDir, 0o755); err != nil {
		return nil, fmt.Errorf("create output directory: %w", err)
	}

	// Files from different Canvas folders can share a name and so map to the
	// same local path. Entries that share a path run sequentially, in listing
	// order, inside one worker so they never write the same file at once and
	// NoOverwrite sees the earlier download, as in the serial loop.
	var pathOrder []string
	byPath := make(map[string][]int)
	for i := range files {
		f := &files[i]
		entry := &entries[i]
		entry.FileID = f.ID
		entry.Filename = f.Filename
		entry.DisplayName = f.DisplayName
		entry.ContentType = f.ContentType
		entry.Size = f.Size

		safeName := filepath.Base(f.Filename)
		if safeName == "." || safeName == string(filepath.Separator) {
			safeName = fmt.Sprintf("file_%s", f.ID)
		}
		entry.LocalPath = filepath.Join(opts.OutDir, safeName)
		// Group case-insensitively: on the default macOS and Windows
		// filesystems Notes.txt and notes.txt are the same file.
		key := strings.ToLower(entry.LocalPath)
		if _, seen := byPath[key]; !seen {
			pathOrder = append(pathOrder, key)
		}
		byPath[key] = append(byPath[key], i)
	}

	sem := make(chan struct{}, conc)
	var wg sync.WaitGroup
	for _, key := range pathOrder {
		indexes := byPath[key]
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				for _, i := range indexes {
					entries[i].DownloadStatus = "error"
					entries[i].Error = ctx.Err().Error()
				}
				return
			}
			defer func() { <-sem }()
			for _, i := range indexes {
				downloadCourseFile(ctx, client, &files[i], &entries[i], opts.NoOverwrite)
			}
		}()
	}
	wg.Wait()

	for i := range entries {
		switch entries[i].DownloadStatus {
		case "error":
			result.Failed++
		default:
			result.Downloaded++
		}
	}

	manifestJSONPath := filepath.Join(opts.OutDir, "manifest.json")
	jsonData, jsonErr := json.MarshalIndent(result.Entries, "", "  ")
	if jsonErr != nil {
		return result, fmt.Errorf("marshal manifest: %w", jsonErr)
	}
	if writeErr := os.WriteFile(manifestJSONPath, jsonData, 0o644); writeErr != nil {
		return result, fmt.Errorf("write manifest.json: %w", writeErr)
	}
	result.ManifestPath = manifestJSONPath

	manifestNDJSONPath := filepath.Join(opts.OutDir, "manifest.ndjson")
	ndjsonFile, ndErr := os.Create(manifestNDJSONPath)
	if ndErr != nil {
		return result, fmt.Errorf("create manifest.ndjson: %w", ndErr)
	}
	defer ndjsonFile.Close()
	bw := bufio.NewWriter(ndjsonFile)
	enc := json.NewEncoder(bw)
	for _, entry := range result.Entries {
		if encErr := enc.Encode(entry); encErr != nil {
			return result, fmt.Errorf("encode manifest.ndjson entry: %w", encErr)
		}
	}
	if err := bw.Flush(); err != nil {
		return result, fmt.Errorf("flush manifest.ndjson: %w", err)
	}

	return result, nil
}

// downloadCourseFile downloads one listed file into entry.LocalPath and
// records the outcome on entry.
func downloadCourseFile(ctx context.Context, client *Client, f *File, entry *FileManifestEntry, noOverwrite bool) {
	if noOverwrite {
		if _, statErr := os.Stat(entry.LocalPath); statErr == nil {
			entry.DownloadStatus = "skipped"
			return
		}
	}
	if err := ctx.Err(); err != nil {
		entry.DownloadStatus = "error"
		entry.Error = err.Error()
		return
	}

	outFile, createErr := os.Create(entry.LocalPath)
	if createErr != nil {
		entry.DownloadStatus = "error"
		entry.Error = createErr.Error()
		return
	}
	defer outFile.Close()

	var dlErr error
	if f.URL != "" {
		dlErr = DownloadURL(ctx, client, f.URL, outFile)
	} else {
		dlErr = DownloadFile(ctx, client, f.ID, outFile)
	}
	if dlErr != nil {
		entry.DownloadStatus = "error"
		entry.Error = dlErr.Error()
		return
	}
	entry.DownloadStatus = "ok"
}
