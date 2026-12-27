package canvas

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
)

// parallelPageConcurrency bounds the worker pool used for numbered parallel
// pagination. Values outside [1,8] are clamped.
var parallelPageConcurrency = 4

func clampConcurrency(n int) int {
	if n < 1 {
		return 1
	}
	if n > 8 {
		return 8
	}
	return n
}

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
		switch rel {
		case "current", "next", "last", "first", "prev":
			links[rel] = linkURL
			continue
		}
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
		query.Set("per_page", strconv.Itoa(pageSize))
	}

	currentPath := path
	var nextAbsoluteURL string
	firstPage := true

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

		links := ParseLinkHeader(linkHeader)
		nextURL := links["next"]
		if nextURL == "" {
			break
		}

		if firstPage {
			firstPage = false
			if handled, err := tryParallelNumbered(ctx, client, links["last"], nextURL, limit, pageSize, &meta, handlePage); handled {
				return meta, err
			}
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

// numberedLastPage extracts the page number from a rel="last" URL, if the URL
// uses numbered pagination (a positive integer `page` query parameter).
func numberedLastPage(lastURL string) (int, bool) {
	parsed, err := url.Parse(lastURL)
	if err != nil {
		return 0, false
	}
	page, err := strconv.Atoi(parsed.Query().Get("page"))
	if err != nil || page < 1 {
		return 0, false
	}
	return page, true
}

// tryParallelNumbered fetches the remaining pages concurrently when the endpoint
// uses numbered pagination (rel="last" with a page parameter). It reports
// handled=false when parallel pagination does not apply and the caller should
// fall back to the serial loop: no rel="last", an unparseable page number, a
// next link that is not a later numbered page, or a positive limit that fits
// within one extra page.
func tryParallelNumbered(ctx context.Context, client *Client, lastURL, nextURL string, limit, pageSize int, meta *PaginationMeta, handlePage pageHandler) (bool, error) {
	if lastURL == "" {
		return false, nil
	}
	lastPage, ok := numberedLastPage(lastURL)
	if !ok || lastPage < 2 {
		return false, nil
	}
	if limit > 0 && pageSize > 0 && limit <= pageSize {
		return false, nil
	}

	template, err := url.Parse(nextURL)
	if err != nil {
		return false, nil
	}
	// Continue from the page the next link points at, which is not page 2
	// when the caller started at a later page (for example --query page=3).
	startPage, err := strconv.Atoi(template.Query().Get("page"))
	if err != nil || startPage < 2 {
		return false, nil
	}
	if startPage > lastPage {
		return false, nil
	}
	absolute := template.Scheme != "" && template.Host != ""

	return true, fetchNumberedPagesParallel(ctx, client, template, absolute, startPage, lastPage, meta, handlePage)
}

type pageFetchResult struct {
	resp *http.Response
	err  error
}

// fetchNumberedPagesParallel fetches pages startPage..lastPage with a bounded
// worker pool and feeds the responses to handlePage in strict page order, so
// item ordering, limit truncation and first-in-page-order error reporting match
// the serial loop. Fetching runs at most parallelPageConcurrency pages ahead of
// the page being consumed, which bounds the number of unread response bodies.
// Every page is fetched through lastPage unless handlePage stops earlier: the
// requested page size does not say how many items a response actually holds.
func fetchNumberedPagesParallel(ctx context.Context, client *Client, template *url.URL, absolute bool, startPage, lastPage int, meta *PaginationMeta, handlePage pageHandler) error {
	pageCount := lastPage - startPage + 1
	workers := clampConcurrency(parallelPageConcurrency)
	if workers > pageCount {
		workers = pageCount
	}

	ctx, cancel := context.WithCancel(ctx)

	chans := make([]chan pageFetchResult, pageCount)
	for i := range chans {
		chans[i] = make(chan pageFetchResult, 1)
	}

	baseQuery := template.Query()
	jobs := make(chan int)
	window := make(chan struct{}, workers)
	var wg sync.WaitGroup
	defer func() {
		cancel()
		wg.Wait()
		// Close bodies of responses that ordered consumption never reached.
		for _, ch := range chans {
			select {
			case res := <-ch:
				if res.resp != nil {
					res.resp.Body.Close()
				}
			default:
			}
		}
	}()
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for page := range jobs {
				u := *template
				q := maps.Clone(baseQuery)
				q.Set("page", strconv.Itoa(page))
				u.RawQuery = q.Encode()

				var resp *http.Response
				var err error
				if absolute {
					resp, err = client.DoURL(ctx, "GET", u.String(), nil)
				} else {
					resp, err = client.Do(ctx, "GET", u.Path, q, nil)
				}
				select {
				case chans[page-startPage] <- pageFetchResult{resp: resp, err: err}:
				case <-ctx.Done():
					if resp != nil {
						resp.Body.Close()
					}
				}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for page := startPage; page <= lastPage; page++ {
			select {
			case <-ctx.Done():
				return
			case window <- struct{}{}:
			}
			select {
			case <-ctx.Done():
				return
			case jobs <- page:
			}
		}
	}()
	for i := 0; i < pageCount; i++ {
		var result pageFetchResult
		select {
		case <-ctx.Done():
			return ctx.Err()
		case result = <-chans[i]:
		}
		if result.err != nil {
			return fmt.Errorf("pagination request failed: %w", result.err)
		}
		meta.RequestCount++

		resp := result.resp
		if resp.StatusCode >= 400 {
			var baseURL string
			if client.cookie != "" && client.token == "" {
				baseURL = client.baseURL
			}
			env := NormalizeError(resp, "GET", baseURL)
			resp.Body.Close()
			return fmt.Errorf("api error (status %d): %s", env.Error.Status, env.Error.Message)
		}

		totalItems, done, err := handlePage(resp)
		resp.Body.Close()
		meta.TotalItems = totalItems
		select {
		case <-window:
		default:
		}
		if err != nil {
			return err
		}
		if done {
			return nil
		}
	}
	return nil
}

func initialItemsCapacity(resp *http.Response, firstPageItems, limit int) int {
	capacity := firstPageItems
	estimated := false

	if linkHeader := resp.Header.Get("Link"); linkHeader != "" {
		links := ParseLinkHeader(linkHeader)
		if lastPage, ok := numberedLastPage(links["last"]); ok {
			currentPage := 1
			if resp.Request != nil && resp.Request.URL != nil {
				if page, err := strconv.Atoi(resp.Request.URL.Query().Get("page")); err == nil && page > 0 {
					currentPage = page
				}
			}
			pagesRemaining := lastPage - currentPage + 1
			maxInt := int(^uint(0) >> 1)
			if pagesRemaining >= 1 && firstPageItems != 0 && pagesRemaining <= maxInt/firstPageItems {
				if total := firstPageItems * pagesRemaining; total > capacity {
					capacity = total
				}
				estimated = true
			}
		}
	}

	if limit > 0 && (!estimated || capacity > limit) {
		capacity = limit
	}
	return capacity
}

// Paginate auto-paginates a Canvas list endpoint and decodes all items.
// If limit > 0, it stops after collecting that many items.
// pageSize controls the per_page query parameter.
func Paginate[T any](ctx context.Context, client *Client, path string, query url.Values, limit, pageSize int) ([]T, PaginationMeta, error) {
	var allItems []T
	firstPage := true
	meta, err := paginatePages(ctx, client, path, query, limit, pageSize, func(resp *http.Response) (int, bool, error) {
		var pageItems []T
		if err := json.NewDecoder(resp.Body).Decode(&pageItems); err != nil {
			return len(allItems), false, fmt.Errorf("failed to decode page: %w", err)
		}
		if firstPage {
			firstPage = false
			if len(pageItems) > 0 {
				if capacity := initialItemsCapacity(resp, len(pageItems), limit); capacity > 0 {
					allItems = make([]T, 0, capacity)
				}
			}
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
