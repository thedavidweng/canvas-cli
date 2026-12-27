package canvas

import (
	"context"
	"fmt"
)

type sendMessagePayload struct {
	Recipients []string `json:"recipients"`
	Subject    string   `json:"subject"`
	Body       string   `json:"body"`
}

type conversationMessagePayload struct {
	Body string `json:"body"`
}

type archiveConversationPayload struct {
	WorkflowState string `json:"workflow_state"`
}

// ListConversations returns all conversations for the authenticated user.
func ListConversations(ctx context.Context, client *Client, opts *RequestOptions) ([]Conversation, PaginationMeta, error) {
	conversations, meta, err := List[Conversation](ctx, client, "/api/v1/conversations", nil, opts.PageSize)
	if err != nil {
		return nil, meta, fmt.Errorf("list conversations: %w", err)
	}

	return conversations, meta, nil
}

// GetConversation returns a single conversation by ID.
func GetConversation(ctx context.Context, client *Client, conversationID string) (Conversation, error) {
	conversation, err := Get[Conversation](ctx, client, fmt.Sprintf("/api/v1/conversations/%s", conversationID))
	if err != nil {
		return conversation, fmt.Errorf("get conversation %s: %w", conversationID, err)
	}

	return conversation, nil
}

// SendMessage creates a new conversation with the given recipients, subject, and body.
func SendMessage(ctx context.Context, client *Client, recipients []string, subject, body string) (Conversation, error) {
	var conversation Conversation
	err := postJSON(ctx, client, "/api/v1/conversations", sendMessagePayload{
		Recipients: recipients,
		Subject:    subject,
		Body:       body,
	}, &conversation)
	if err != nil {
		return Conversation{}, fmt.Errorf("send message: %w", err)
	}

	return conversation, nil
}

// ReplyToConversation adds a message to an existing conversation.
func ReplyToConversation(ctx context.Context, client *Client, conversationID, body string) (Conversation, error) {
	var conversation Conversation
	path := fmt.Sprintf("/api/v1/conversations/%s/add_message", conversationID)
	err := postJSON(ctx, client, path, conversationMessagePayload{Body: body}, &conversation)
	if err != nil {
		return Conversation{}, fmt.Errorf("reply to conversation %s: %w", conversationID, err)
	}

	return conversation, nil
}

// ArchiveConversation archives a conversation by setting its workflow_state to "archived".
func ArchiveConversation(ctx context.Context, client *Client, conversationID string) error {
	path := fmt.Sprintf("/api/v1/conversations/%s", conversationID)
	if err := putJSON[struct{}](ctx, client, path, archiveConversationPayload{WorkflowState: "archived"}, nil); err != nil {
		return fmt.Errorf("archive conversation %s: %w", conversationID, err)
	}

	return nil
}
