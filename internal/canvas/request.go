package canvas

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
)

// ResponseMeta captures metadata from a Canvas API response.
type ResponseMeta struct {
	RateLimit  *RateLimit     `json:"rate_limit,omitempty"`
	Pagination PaginationMeta `json:"pagination"`
	Warnings   []string       `json:"warnings,omitempty"`
}

// Request executes a Canvas API request with optional pagination and decoding.
func Request(ctx context.Context, client *Client, opts *RequestOptions) (*ResponseMeta, error) {
	meta := &ResponseMeta{}

	if opts.Paginate {
		if opts.DecodeInto == nil {
			return meta, fmt.Errorf("decodeInto required when paginate is true")
		}

		pageSize := opts.PageSize
		if pageSize == 0 {
			pageSize = 100
		}

		pagMeta, err := paginateInto(ctx, client, opts.PathOrURL, opts.Query, opts.Limit, pageSize, opts.DecodeInto)
		if err != nil {
			return meta, fmt.Errorf("pagination failed: %w", err)
		}
		meta.Pagination = pagMeta
		return meta, nil
	}

	resp, err := client.DoWithHeaders(ctx, opts.Method, opts.PathOrURL, opts.Query, opts.Body, opts.Headers)
	if err != nil {
		return meta, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	meta.RateLimit = CaptureRateMeta(resp)

	if resp.StatusCode >= 400 {
		env := NormalizeError(resp, opts.Method)
		return meta, fmt.Errorf("api error: %s (status %d)", env.Error.Message, env.Error.Status)
	}

	if opts.DecodeInto != nil {
		decoder := json.NewDecoder(resp.Body)
		if err := decoder.Decode(opts.DecodeInto); err != nil {
			return meta, fmt.Errorf("failed to decode response: %w", err)
		}
	}

	return meta, nil
}

func paginateInto(ctx context.Context, client *Client, path string, query url.Values, limit, pageSize int, dst any) (PaginationMeta, error) {
	dstVal := reflect.ValueOf(dst)
	if dstVal.Kind() != reflect.Pointer || dstVal.Elem().Kind() != reflect.Slice {
		return PaginationMeta{}, fmt.Errorf("paginateInto: dst must be a pointer to slice, got %T", dst)
	}
	sliceVal := dstVal.Elem()

	meta, err := paginatePages(ctx, client, path, query, limit, pageSize, func(resp *http.Response) (int, bool, error) {
		pagePtr := reflect.New(sliceVal.Type())
		if err := json.NewDecoder(resp.Body).Decode(pagePtr.Interface()); err != nil {
			if _, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
				return sliceVal.Len(), false, fmt.Errorf("failed to decode item: %w", err)
			}
			return sliceVal.Len(), false, fmt.Errorf("failed to decode page: %w", err)
		}

		pageVal := pagePtr.Elem()
		if limit > 0 {
			remaining := limit - sliceVal.Len()
			if remaining <= 0 {
				return sliceVal.Len(), true, nil
			}
			if pageVal.Len() > remaining {
				pageVal = pageVal.Slice(0, remaining)
			}
		}

		sliceVal = reflect.AppendSlice(sliceVal, pageVal)
		return sliceVal.Len(), limit > 0 && sliceVal.Len() >= limit, nil
	})
	if err != nil {
		return meta, err
	}

	dstVal.Elem().Set(sliceVal)
	return meta, nil
}
