package canvas

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// PaginationMeta captures pagination statistics for a request.
type PaginationMeta struct {
	Paginated    bool `json:"paginated"`
	PageSize     int  `json:"page_size"`
	Limit        int  `json:"limit"`
	RequestCount int  `json:"request_count"`
	TotalItems   int  `json:"total_items"`
}

// ParseLinkHeader extracts rel=URL pairs from a Canvas Link header.
func ParseLinkHeader(header string) map[string]string {
	links := make(map[string]string, 4)
	rest := header
	for rest != "" {
		var part string
		if idx := strings.IndexByte(rest, ','); idx >= 0 {
			part, rest = rest[:idx], rest[idx+1:]
		} else {
			part, rest = rest, ""
		}
		parseLinkPart(part, links)
	}
	return links
}

func parseLinkPart(part string, links map[string]string) {
	part = strings.TrimSpace(part)
	if !strings.HasPrefix(part, "<") {
		return
	}
	end := strings.IndexByte(part, '>')
	if end < 2 {
		return
	}
	linkURL := part[1:end]
	attrs := strings.TrimSpace(part[end+1:])
	if !strings.HasPrefix(attrs, ";") {
		return
	}
	attrs = attrs[1:]
	for attrs != "" {
		var attr string
		if idx := strings.IndexByte(attrs, ';'); idx >= 0 {
			attr, attrs = attrs[:idx], attrs[idx+1:]
		} else {
			attr, attrs = attrs, ""
		}
		name, value, ok := strings.Cut(strings.TrimSpace(attr), "=")
		if !ok || name != "rel" {
			continue
		}
		rel := strings.Trim(value, `"`)
		links[strings.ToLower(rel)] = linkURL
	}
}

type pageHandler func(*http.Response) (totalItems int, done bool, err error)

func paginatePages(ctx context.Context, client *Client, path string, query url.Values, limit, pageSize int, handlePage pageHandler) (PaginationMeta, error) {
	meta := PaginationMeta{
		Paginated: true,
		PageSize:  pageSize,
		Limit:     limit,
	}

	if query == nil {
		query = url.Values{}
	}
	if pageSize > 0 {
		query.Set("per_page", fmt.Sprintf("%d", pageSize))
	}

	currentPath := path
	var nextAbsoluteURL string

	for {
		select {
		case <-ctx.Done():
			return meta, ctx.Err()
		default:
		}

		var resp *http.Response
		var err error
		if nextAbsoluteURL != "" {
			resp, err = client.DoURL(ctx, "GET", nextAbsoluteURL, nil)
		} else {
			resp, err = client.Do(ctx, "GET", currentPath, query, nil)
		}
		if err != nil {
			return meta, fmt.Errorf("pagination request failed: %w", err)
		}

		meta.RequestCount++

		if resp.StatusCode >= 400 {
			var baseURL string
			if client.cookie != "" && client.token == "" {
				baseURL = client.baseURL
			}
			env := NormalizeError(resp, "GET", baseURL)
			resp.Body.Close()
			return meta, fmt.Errorf("api error (status %d): %s", env.Error.Status, env.Error.Message)
		}

		totalItems, done, err := handlePage(resp)
		resp.Body.Close()
		meta.TotalItems = totalItems
		if err != nil {
			return meta, err
		}
		if done {
			break
		}

		linkHeader := resp.Header.Get("Link")
		if linkHeader == "" {
			break
		}

		nextURL := ParseLinkHeader(linkHeader)["next"]
		if nextURL == "" {
			break
		}

		parsed, err := url.Parse(nextURL)
		if err != nil {
			return meta, fmt.Errorf("failed to parse next URL: %w", err)
		}

		if parsed.Scheme != "" && parsed.Host != "" {
			nextAbsoluteURL = nextURL
			currentPath = ""
			query = nil
		} else {
			nextAbsoluteURL = ""
			currentPath = parsed.Path
			if parsed.RawQuery != "" {
				query = parsed.Query()
			} else {
				query = nil
			}
		}
	}

	return meta, nil
}

// Paginate auto-paginates a Canvas list endpoint and decodes all items.
// If limit > 0, it stops after collecting that many items.
// pageSize controls the per_page query parameter.
func Paginate[T any](ctx context.Context, client *Client, path string, query url.Values, limit, pageSize int) ([]T, PaginationMeta, error) {
	var allItems []T
	meta, err := paginatePages(ctx, client, path, query, limit, pageSize, func(resp *http.Response) (int, bool, error) {
		var pageItems []T
		if err := json.NewDecoder(resp.Body).Decode(&pageItems); err != nil {
			return len(allItems), false, fmt.Errorf("failed to decode page: %w", err)
		}

		if limit > 0 {
			remaining := limit - len(allItems)
			if remaining <= 0 {
				return len(allItems), true, nil
			}
			if len(pageItems) > remaining {
				pageItems = pageItems[:remaining]
			}
		}

		allItems = append(allItems, pageItems...)
		return len(allItems), limit > 0 && len(allItems) >= limit, nil
	})
	return allItems, meta, err
}
