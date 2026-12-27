package canvas

import (
	"context"
	"fmt"
	"net/url"
)

type discussionMessagePayload struct {
	Message string `json:"message"`
}

type createDiscussionPayload struct {
	Title   string `json:"title"`
	Message string `json:"message"`
}

// ListDiscussions returns all discussion topics for a course.
func ListDiscussions(ctx context.Context, client *Client, courseID string, query url.Values) ([]DiscussionTopic, PaginationMeta, error) {
	path := fmt.Sprintf("/api/v1/courses/%s/discussion_topics", courseID)
	discussions, meta, err := List[DiscussionTopic](ctx, client, path, query, 100)
	if err != nil {
		return nil, meta, fmt.Errorf("list discussions for course %s: %w", courseID, err)
	}

	return discussions, meta, nil
}

// GetDiscussion returns a single discussion topic by ID.
func GetDiscussion(ctx context.Context, client *Client, courseID, discussionID string) (DiscussionTopic, error) {
	topic, err := Get[DiscussionTopic](ctx, client, fmt.Sprintf("/api/v1/courses/%s/discussion_topics/%s", courseID, discussionID))
	if err != nil {
		return topic, fmt.Errorf("get discussion %s in course %s: %w", discussionID, courseID, err)
	}

	return topic, nil
}

// ListDiscussionEntries returns all entries (replies) for a discussion topic.
func ListDiscussionEntries(ctx context.Context, client *Client, courseID, discussionID string, query url.Values) ([]DiscussionEntry, PaginationMeta, error) {
	path := fmt.Sprintf("/api/v1/courses/%s/discussion_topics/%s/entries", courseID, discussionID)
	entries, meta, err := List[DiscussionEntry](ctx, client, path, query, 100)
	if err != nil {
		return nil, meta, fmt.Errorf("list entries for discussion %s in course %s: %w", discussionID, courseID, err)
	}

	return entries, meta, nil
}

// ReplyToDiscussion posts a new top-level entry to a discussion topic.
func ReplyToDiscussion(ctx context.Context, client *Client, courseID, discussionID, message string) (DiscussionEntry, error) {
	var entry DiscussionEntry
	path := fmt.Sprintf("/api/v1/courses/%s/discussion_topics/%s/entries", courseID, discussionID)
	err := postJSON(ctx, client, path, discussionMessagePayload{Message: message}, &entry)
	if err != nil {
		return entry, fmt.Errorf("reply to discussion %s in course %s: %w", discussionID, courseID, err)
	}

	return entry, nil
}

// CreateDiscussion creates a new discussion topic for a course.
func CreateDiscussion(ctx context.Context, client *Client, courseID, title, message string) (DiscussionTopic, error) {
	var topic DiscussionTopic
	path := fmt.Sprintf("/api/v1/courses/%s/discussion_topics", courseID)
	err := postJSON(ctx, client, path, createDiscussionPayload{Title: title, Message: message}, &topic)
	if err != nil {
		return topic, fmt.Errorf("create discussion in course %s: %w", courseID, err)
	}
	return topic, nil
}

// ReplyToEntry posts a reply to an existing discussion entry.
func ReplyToEntry(ctx context.Context, client *Client, courseID, discussionID, entryID, message string) (DiscussionEntry, error) {
	var entry DiscussionEntry
	path := fmt.Sprintf("/api/v1/courses/%s/discussion_topics/%s/entries/%s/replies", courseID, discussionID, entryID)
	err := postJSON(ctx, client, path, discussionMessagePayload{Message: message}, &entry)
	if err != nil {
		return entry, fmt.Errorf("reply to entry %s in discussion %s in course %s: %w", entryID, discussionID, courseID, err)
	}

	return entry, nil
}
