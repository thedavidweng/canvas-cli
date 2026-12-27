package canvas

import (
	"context"
	"fmt"
	"net/url"
)

// ListAssignments returns all assignments for a course.
func ListAssignments(ctx context.Context, client *Client, courseID string, query url.Values) ([]Assignment, PaginationMeta, error) {
	assignments, meta, err := List[Assignment](ctx, client, fmt.Sprintf("/api/v1/courses/%s/assignments", courseID), query, 100)
	if err != nil {
		return nil, meta, fmt.Errorf("list assignments for course %s: %w", courseID, err)
	}

	return assignments, meta, nil
}

// GetAssignment returns a single assignment by ID.
func GetAssignment(ctx context.Context, client *Client, courseID, assignmentID string) (Assignment, error) {
	assignment, err := Get[Assignment](ctx, client, fmt.Sprintf("/api/v1/courses/%s/assignments/%s", courseID, assignmentID))
	if err != nil {
		return assignment, fmt.Errorf("get assignment %s in course %s: %w", assignmentID, courseID, err)
	}

	return assignment, nil
}

// ListAssignmentGroups returns all assignment groups for a course.
func ListAssignmentGroups(ctx context.Context, client *Client, courseID string) ([]AssignmentGroup, error) {
	query := url.Values{
		"include[]": {"assignments"},
	}

	groups, _, err := List[AssignmentGroup](ctx, client, fmt.Sprintf("/api/v1/courses/%s/assignment_groups", courseID), query, 100)
	if err != nil {
		return nil, fmt.Errorf("list assignment groups for course %s: %w", courseID, err)
	}

	return groups, nil
}
