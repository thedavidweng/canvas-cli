package canvas

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// GetFile returns metadata for a single file by ID.
func GetFile(ctx context.Context, client *Client, fileID string) (File, error) {
	return Get[File](ctx, client, fmt.Sprintf("/api/v1/files/%s", fileID))
}

// ListFiles returns all files for a course.
// It sends GET /api/v1/courses/{courseID}/files with the given query parameters.
// The per_page parameter defaults to 100.
func ListFiles(ctx context.Context, client *Client, courseID string, query url.Values) ([]File, PaginationMeta, error) {
	if query == nil {
		query = url.Values{}
	}
	return List[File](ctx, client, fmt.Sprintf("/api/v1/courses/%s/files", courseID), query, 100)
}

// DownloadURL streams the content at rawURL into w.
func DownloadURL(ctx context.Context, client *Client, rawURL string, w io.Writer) error {
	if rawURL == "" {
		return fmt.Errorf("download URL is empty")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("parse file URL: %w", err)
	}

	// Same-host URLs go through Do so they keep the retry policy for 429,
	// rate-limited 403 and 5xx responses; other hosts use DoURL, which does
	// not send Canvas credentials.
	var resp *http.Response
	if parsed.IsAbs() && !urlHostMatches(client.baseURL, rawURL) {
		resp, err = client.DoURL(ctx, "GET", rawURL, nil)
	} else {
		resp, err = client.Do(ctx, "GET", parsed.Path, parsed.Query(), nil)
	}
	if err != nil {
		return fmt.Errorf("download file: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return fmt.Errorf("download file: status %d", resp.StatusCode)
	}

	if _, err := io.Copy(w, resp.Body); err != nil {
		return fmt.Errorf("write file content: %w", err)
	}
	return nil
}

// DownloadFile downloads a file by its ID into w by fetching its metadata
// and delegating to DownloadURL.
func DownloadFile(ctx context.Context, client *Client, fileID string, w io.Writer) error {
	file, err := GetFile(ctx, client, fileID)
	if err != nil {
		return err
	}
	if file.URL == "" {
		return fmt.Errorf("file %s: download URL is empty", fileID)
	}
	if err := DownloadURL(ctx, client, file.URL, w); err != nil {
		return fmt.Errorf("file %s: %w", fileID, err)
	}
	return nil
}
