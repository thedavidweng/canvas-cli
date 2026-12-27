package canvas

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// List fetches a paginated list of items from the Canvas API.
func List[T any](ctx context.Context, client *Client, path string, query url.Values, pageSize int) ([]T, PaginationMeta, error) {
	if pageSize == 0 {
		pageSize = 100
	}
	items, meta, err := Paginate[T](ctx, client, path, query, 0, pageSize)
	if err != nil {
		return nil, meta, fmt.Errorf("list %s: %w", path, err)
	}
	return items, meta, nil
}

// Get fetches a single item from the Canvas API.
func Get[T any](ctx context.Context, client *Client, path string) (T, error) {
	item, err := getQuery[T](ctx, client, path, nil)
	if err != nil {
		return item, fmt.Errorf("get %s: %w", path, err)
	}
	return item, nil
}

func getQuery[T any](ctx context.Context, client *Client, path string, query url.Values) (T, error) {
	var item T
	_, err := Request(ctx, client, &RequestOptions{
		Method:     http.MethodGet,
		PathOrURL:  path,
		Query:      query,
		DecodeInto: &item,
	})
	return item, err
}

var jsonContentTypeHeader = http.Header{"Content-Type": {"application/json"}}

func doJSON[T any](ctx context.Context, client *Client, method, path string, payload any, decodeInto *T) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal json request: %w", err)
	}
	var target any
	if decodeInto != nil {
		target = decodeInto
	}
	_, err = Request(ctx, client, &RequestOptions{
		Method:     method,
		PathOrURL:  path,
		Body:       bytes.NewReader(body),
		Headers:    jsonContentTypeHeader,
		DecodeInto: target,
	})
	return err
}

func postJSON[T any](ctx context.Context, client *Client, path string, payload any, decodeInto *T) error {
	return doJSON(ctx, client, http.MethodPost, path, payload, decodeInto)
}

func putJSON[T any](ctx context.Context, client *Client, path string, payload any, decodeInto *T) error {
	return doJSON(ctx, client, http.MethodPut, path, payload, decodeInto)
}
