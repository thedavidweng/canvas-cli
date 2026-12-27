package canvas

import (
	"context"
	"fmt"
	"net/url"
)

// ListEnrollments returns all enrollments for a course.
// The opts parameter controls additional query parameters, pagination limit, and page size.
func ListEnrollments(ctx context.Context, client *Client, courseID string, opts *RequestOptions) ([]Enrollment, PaginationMeta, error) {
	query := opts.Query
	if query == nil {
		query = url.Values{}
	}
	query.Set("include[]", "total_scores")

	path := fmt.Sprintf("/api/v1/courses/%s/enrollments", courseID)
	enrollments, meta, err := Paginate[Enrollment](ctx, client, path, query, opts.Limit, 100)
	if err != nil {
		return nil, meta, fmt.Errorf("list enrollments for course %s: %w", courseID, err)
	}

	return enrollments, meta, nil
}
