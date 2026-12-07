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
// Keys are normalized to lowercase.
func ParseLinkHeader(header string) map[string]string {
	links := make(map[string]string, 4)
	for rest := header; rest != ""; {
		part, remaining, found := strings.Cut(rest, ",")
		if found {
			rest = remaining
		} else {
			rest = ""
		}
		part = strings.TrimSpace(part)

		urlPart, params, ok := strings.Cut(part, ";")
		if !ok {
			continue
		}
		urlPart = strings.TrimSpace(urlPart)
		if len(urlPart) < 2 || urlPart[0] != '<' || urlPart[len(urlPart)-1] != '>' {
			continue
		}
		linkURL := urlPart[1 : len(urlPart)-1]

		for params != "" {
			param, remainingParams, found := strings.Cut(params, ";")
			if found {
				params = remainingParams
			} else {
				params = ""
			}
			param = strings.TrimSpace(param)
			if rel, ok := strings.CutPrefix(param, "rel="); ok {
				rel = strings.Trim(rel, `"`)
				links[strings.ToLower(rel)] = linkURL
			}
		}
	}
	return links
}

func paginatePages(ctx context.Context, client *Client, path string, query url.Values, limit, pageSize int, handlePage func(*http.Response) (bool, error)) (PaginationMeta, error) {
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

		stop, err := handlePage(resp)
		resp.Body.Close()
		if err != nil {
			return meta, err
		}
		if stop {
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
func Paginate[T any](ctx context.Context, client *Client, path string, query url.Values, limit, pageSize int) ([]T, PaginationMeta, error) {
	var allItems []T
	meta, err := paginatePages(ctx, client, path, query, limit, pageSize, func(resp *http.Response) (bool, error) {
		var pageItems []T
		if err := json.NewDecoder(resp.Body).Decode(&pageItems); err != nil {
			return false, fmt.Errorf("failed to decode page: %w", err)
		}

		if limit > 0 {
			remaining := limit - len(allItems)
			if remaining <= 0 {
				return true, nil
			}
			if len(pageItems) > remaining {
				pageItems = pageItems[:remaining]
			}
		}
		allItems = append(allItems, pageItems...)
		return limit > 0 && len(allItems) >= limit, nil
	})
	if err != nil {
		return allItems, meta, err
	}
	meta.TotalItems = len(allItems)
	return allItems, meta, nil
}
