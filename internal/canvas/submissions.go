package canvas

import (
	"context"
	"fmt"
	"net/url"
)

// SubmissionRequest holds the parameters for submitting an assignment.
type SubmissionRequest struct {
	SubmissionType string   `json:"submission_type"`
	Body           string   `json:"body,omitempty"`
	URL            string   `json:"url,omitempty"`
	FileIDs        []string `json:"file_ids,omitempty"`
}

type submitAssignmentPayload struct {
	Submission SubmissionRequest `json:"submission"`
}

// validSubmissionTypes is the set of submission types accepted by this client.
var validSubmissionTypes = map[string]bool{
	"online_text_entry": true,
	"online_url":        true,
	"online_upload":     true,
}

// GetSubmission returns a single submission for a specific user and assignment.
func GetSubmission(ctx context.Context, client *Client, courseID, assignmentID, userID string) (Submission, error) {
	sub, err := Get[Submission](ctx, client, fmt.Sprintf(
		"/api/v1/courses/%s/assignments/%s/submissions/%s",
		courseID, assignmentID, userID,
	))
	if err != nil {
		return sub, fmt.Errorf("get submission for user %s assignment %s in course %s: %w", userID, assignmentID, courseID, err)
	}

	return sub, nil
}

// ListSubmissions returns all submissions for an assignment in a course.
// The opts parameter controls additional query parameters, pagination limit, and page size.
func ListSubmissions(ctx context.Context, client *Client, courseID, assignmentID string, opts *RequestOptions) ([]Submission, PaginationMeta, error) {
	query := url.Values{}
	for k, vs := range opts.Query {
		for _, v := range vs {
			query.Add(k, v)
		}
	}
	query.Add("include[]", "user")

	path := fmt.Sprintf("/api/v1/courses/%s/assignments/%s/submissions", courseID, assignmentID)
	submissions, meta, err := Paginate[Submission](ctx, client, path, query, opts.Limit, 100)
	if err != nil {
		return nil, meta, fmt.Errorf("list submissions for assignment %s in course %s: %w", assignmentID, courseID, err)
	}

	return submissions, meta, nil
}

// SubmitAssignment posts a submission for an assignment.
// The submission_type must be one of: online_text_entry, online_url, online_upload.
func SubmitAssignment(ctx context.Context, client *Client, courseID, assignmentID string, sub SubmissionRequest) (Submission, error) {
	var result Submission

	if !validSubmissionTypes[sub.SubmissionType] {
		return result, fmt.Errorf("invalid submission type %q: must be one of online_text_entry, online_url, online_upload", sub.SubmissionType)
	}

	path := fmt.Sprintf("/api/v1/courses/%s/assignments/%s/submissions", courseID, assignmentID)
	err := postJSON(ctx, client, path, submitAssignmentPayload{Submission: sub}, &result)
	if err != nil {
		return result, fmt.Errorf("submit assignment %s in course %s: %w", assignmentID, courseID, err)
	}

	return result, nil
}
