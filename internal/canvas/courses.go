package canvas

import (
	"context"
	"fmt"
	"net/url"
	"slices"
)

// ListCourses returns all courses for the authenticated user.
func ListCourses(ctx context.Context, client *Client, query url.Values) ([]Course, PaginationMeta, error) {
	courses, meta, err := List[Course](ctx, client, "/api/v1/courses", query, 100)
	if err != nil {
		return nil, meta, fmt.Errorf("list courses: %w", err)
	}

	return courses, meta, nil
}

// GetCourse returns a single course by ID.
func GetCourse(ctx context.Context, client *Client, courseID string, query url.Values) (Course, error) {
	copied := url.Values{}
	for k, vs := range query {
		for _, v := range vs {
			copied.Add(k, v)
		}
	}
	query = copied

	includes := query["include[]"]
	hasTerm := slices.Contains(includes, "term")
	if !hasTerm {
		query.Add("include[]", "term")
	}

	course, err := getQuery[Course](ctx, client, fmt.Sprintf("/api/v1/courses/%s", courseID), query)
	if err != nil {
		return course, fmt.Errorf("get course %s: %w", courseID, err)
	}

	return course, nil
}

// ListCourseTabs returns the navigation tabs for a course.
func ListCourseTabs(ctx context.Context, client *Client, courseID string) ([]Tab, error) {
	tabs, err := Get[[]Tab](ctx, client, fmt.Sprintf("/api/v1/courses/%s/tabs", courseID))
	if err != nil {
		return nil, fmt.Errorf("list course tabs %s: %w", courseID, err)
	}

	return tabs, nil
}
