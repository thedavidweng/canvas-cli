package canvas

import (
	"context"
	"fmt"
)

// GetActivityStream returns the user's activity stream.
func GetActivityStream(ctx context.Context, client *Client) ([]ActivityItem, error) {
	items, err := Get[[]ActivityItem](ctx, client, "/api/v1/users/self/activity_stream")
	if err != nil {
		return nil, fmt.Errorf("get activity stream: %w", err)
	}
	return items, nil
}

// GetTodoItems returns the user's todo items.
func GetTodoItems(ctx context.Context, client *Client) ([]TodoItem, error) {
	items, err := Get[[]TodoItem](ctx, client, "/api/v1/users/self/todo")
	if err != nil {
		return nil, fmt.Errorf("get todo items: %w", err)
	}
	return items, nil
}

// GetUpcomingEvents returns the user's upcoming events.
func GetUpcomingEvents(ctx context.Context, client *Client) ([]UpcomingEvent, error) {
	items, err := Get[[]UpcomingEvent](ctx, client, "/api/v1/users/self/upcoming_events")
	if err != nil {
		return nil, fmt.Errorf("get upcoming events: %w", err)
	}
	return items, nil
}
