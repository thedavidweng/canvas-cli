package canvas

import (
	"context"
	"fmt"
	"net/url"
)

type createAnnouncementPayload struct {
	IsAnnouncement bool   `json:"is_announcement"`
	Title          string `json:"title"`
	Message        string `json:"message"`
}

// ListAnnouncements returns all announcements for a course.
func ListAnnouncements(ctx context.Context, client *Client, courseID string, query url.Values) ([]DiscussionTopic, PaginationMeta, error) {
	if query == nil {
		query = url.Values{}
	}
	query.Set("context_codes[]", fmt.Sprintf("course_%s", courseID))

	announcements, meta, err := List[DiscussionTopic](ctx, client, "/api/v1/announcements", query, 100)
	if err != nil {
		return nil, meta, fmt.Errorf("list announcements for course %s: %w", courseID, err)
	}

	return announcements, meta, nil
}

// GetAnnouncement returns a single announcement by ID.
func GetAnnouncement(ctx context.Context, client *Client, courseID, announcementID string) (DiscussionTopic, error) {
	topic, err := Get[DiscussionTopic](ctx, client, fmt.Sprintf("/api/v1/courses/%s/discussion_topics/%s", courseID, announcementID))
	if err != nil {
		return topic, fmt.Errorf("get announcement %s in course %s: %w", announcementID, courseID, err)
	}
	return topic, nil
}

// CreateAnnouncement creates a new announcement for a course.
func CreateAnnouncement(ctx context.Context, client *Client, courseID, title, message string) (DiscussionTopic, error) {
	var topic DiscussionTopic
	err := postJSON(ctx, client, fmt.Sprintf("/api/v1/courses/%s/discussion_topics", courseID), createAnnouncementPayload{
		IsAnnouncement: true,
		Title:          title,
		Message:        message,
	}, &topic)
	if err != nil {
		return topic, fmt.Errorf("create announcement in course %s: %w", courseID, err)
	}

	return topic, nil
}
