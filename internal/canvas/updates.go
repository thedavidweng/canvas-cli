package canvas

import (
	"context"
	"fmt"
)

type updateAssignmentPayload struct {
	Assignment map[string]any `json:"assignment"`
}

type updatePagePayload struct {
	WikiPage map[string]any `json:"wiki_page"`
}

type modulePublishFields struct {
	Published bool `json:"published"`
}

type publishModulePayload struct {
	Module modulePublishFields `json:"module"`
}

// UpdateAssignment updates an assignment with the given fields.
func UpdateAssignment(ctx context.Context, client *Client, courseID, assignmentID string, updates map[string]any) (Assignment, error) {
	var a Assignment
	path := fmt.Sprintf("/api/v1/courses/%s/assignments/%s", courseID, assignmentID)
	err := putJSON(ctx, client, path, updateAssignmentPayload{Assignment: updates}, &a)
	if err != nil {
		return a, fmt.Errorf("update assignment %s in course %s: %w", assignmentID, courseID, err)
	}

	return a, nil
}

// UpdatePage updates a wiki page with the given fields.
func UpdatePage(ctx context.Context, client *Client, courseID, pageURL string, updates map[string]any) (Page, error) {
	var page Page
	path := fmt.Sprintf("/api/v1/courses/%s/pages/%s", courseID, pageURL)
	err := putJSON(ctx, client, path, updatePagePayload{WikiPage: updates}, &page)
	if err != nil {
		return page, fmt.Errorf("update page %s in course %s: %w", pageURL, courseID, err)
	}

	return page, nil
}

// PublishModule publishes or unpublishes a module.
func PublishModule(ctx context.Context, client *Client, courseID, moduleID string, published bool) (Module, error) {
	var mod Module
	path := fmt.Sprintf("/api/v1/courses/%s/modules/%s", courseID, moduleID)
	err := putJSON(ctx, client, path, publishModulePayload{Module: modulePublishFields{Published: published}}, &mod)
	if err != nil {
		return mod, fmt.Errorf("publish module %s in course %s: %w", moduleID, courseID, err)
	}

	return mod, nil
}
