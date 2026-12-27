package canvas

import (
	"context"
	"fmt"
	"net/url"
)

// ListUsers returns all users in a course filtered by enrollment type.
// The opts parameter controls additional query parameters, pagination limit, and page size.
func ListUsers(ctx context.Context, client *Client, courseID string, opts *RequestOptions) ([]User, PaginationMeta, error) {
	query := opts.Query
	if query == nil {
		query = url.Values{}
	}
	if query.Get("enrollment_type[]") == "" {
		query.Set("enrollment_type[]", "student")
	}

	path := fmt.Sprintf("/api/v1/courses/%s/users", courseID)
	users, meta, err := Paginate[User](ctx, client, path, query, opts.Limit, 100)
	if err != nil {
		return nil, meta, fmt.Errorf("list users for course %s: %w", courseID, err)
	}

	return users, meta, nil
}
