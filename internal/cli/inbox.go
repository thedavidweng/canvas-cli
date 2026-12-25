package cli

import (
	"context"
	"fmt"
	"io"
	"net/url"

	"github.com/spf13/cobra"

	"github.com/thedavidweng/canvas-cli/internal/canvas"
	"github.com/thedavidweng/canvas-cli/internal/safety"
)

// NewInboxCmd returns the `inbox` parent command.
func NewInboxCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "inbox",
		Short: "Manage inbox conversations",
		Long:  `List, get, send, and manage Canvas inbox conversations.`,
	}

	cmd.AddCommand(newInboxListCmd())
	cmd.AddCommand(newInboxGetCmd())
	cmd.AddCommand(newInboxSendCmd())
	cmd.AddCommand(newInboxReplyCmd())
	cmd.AddCommand(newInboxArchiveCmd())

	return cmd
}

func newInboxListCmd() *cobra.Command {
	return newListCommand(listCommandSpec[canvas.Conversation]{
		use: "list", short: "List inbox conversations", name: "inbox.list",
		fetch: func(ctx context.Context, client *canvas.Client, _ *cobra.Command, _ []string, _ url.Values) ([]canvas.Conversation, error) {
			items, _, err := canvas.ListConversations(ctx, client, &canvas.RequestOptions{PageSize: 100})
			return items, err
		},
		columns: []listColumnSpec[canvas.Conversation]{
			column(func(c canvas.Conversation) string { return c.ID }), column(func(c canvas.Conversation) string { return c.WorkflowState }),
			column(func(c canvas.Conversation) string { return c.Subject }),
		},
	})
}

func newInboxGetCmd() *cobra.Command {
	return newGetCommand(getCommandSpec[canvas.Conversation]{
		use: "get CONVERSATION_ID", short: "Get a single conversation", name: "inbox.get", args: cobra.ExactArgs(1),
		fetch: func(ctx context.Context, client *canvas.Client, _ *cobra.Command, args []string) (canvas.Conversation, error) {
			return canvas.GetConversation(ctx, client, args[0])
		},
		render: func(w io.Writer, conversation canvas.Conversation) error {
			fmt.Fprintf(w, "ID:       %s\nSubject:  %s\nState:    %s\nMessages: %d\n", conversation.ID, conversation.Subject, conversation.WorkflowState, conversation.MessageCount)
			if conversation.LastMessage != "" {
				fmt.Fprintf(w, "Last:     %s\n", conversation.LastMessage)
			}
			return nil
		},
	})
}

func newInboxSendCmd() *cobra.Command {
	return newMutationCommand(&mutationCommandSpec{
		use: "send", short: "Send a new inbox message", dryRunUsage: "preview without sending", confirmUsage: "confirm write operation",
		flags: []cliFlagSpec{
			stringFlag("to", "recipient user ID (required)", ""), stringFlag("subject", "message subject (required)", ""), stringFlag("body", "message body (required)", ""),
		},
		required: []string{"to", "subject", "body"},
		prepare: func(cmd *cobra.Command, _ []string) (*MutationSpec, any, error) {
			to, _ := cmd.Flags().GetString("to")
			subject, _ := cmd.Flags().GetString("subject")
			body, _ := cmd.Flags().GetString("body")
			return &MutationSpec{
				Command: "inbox.send", Level: safety.LowRiskWrite, Method: "POST", Path: "/api/v1/conversations",
				PayloadSummary: fmt.Sprintf("to=%s subject=%q body=%s", to, subject, truncateString(body, 120)), AuditBody: body,
			}, nil, nil
		},
		do: func(ctx context.Context, client *canvas.Client, cmd *cobra.Command, _ []string, _ any) (any, int, error) {
			to, _ := cmd.Flags().GetString("to")
			subject, _ := cmd.Flags().GetString("subject")
			body, _ := cmd.Flags().GetString("body")
			conversation, err := canvas.SendMessage(ctx, client, []string{to}, subject, body)
			if err != nil {
				return nil, 0, err
			}
			return &conversation, 200, nil
		},
		human: func(w io.Writer, data any, _ *cobra.Command, _ []string) error {
			conversation, _ := data.(*canvas.Conversation)
			fmt.Fprintf(w, "Message sent (conversation %s)\n", conversation.ID)
			return nil
		},
	})
}

func newInboxReplyCmd() *cobra.Command {
	return newMutationCommand(&mutationCommandSpec{
		use: "reply CONVERSATION_ID", short: "Reply to an inbox conversation", args: cobra.ExactArgs(1), dryRunUsage: "preview without sending", confirmUsage: "confirm write operation",
		flags: []cliFlagSpec{stringFlag("body", "reply message body (required)", "")}, required: []string{"body"},
		prepare: func(cmd *cobra.Command, args []string) (*MutationSpec, any, error) {
			body, _ := cmd.Flags().GetString("body")
			return &MutationSpec{
				Command: "inbox.reply", Level: safety.LowRiskWrite, Method: "POST",
				Path: fmt.Sprintf("/api/v1/conversations/%s/add_message", args[0]), ResourceIDs: []string{args[0]},
				PayloadSummary: fmt.Sprintf("body=%s", truncateString(body, 120)), AuditBody: body,
			}, nil, nil
		},
		do: func(ctx context.Context, client *canvas.Client, cmd *cobra.Command, args []string, _ any) (any, int, error) {
			body, _ := cmd.Flags().GetString("body")
			_, err := canvas.ReplyToConversation(ctx, client, args[0], body)
			if err != nil {
				return nil, 0, err
			}
			return nil, 200, nil
		},
		human: func(w io.Writer, _ any, _ *cobra.Command, _ []string) error {
			fmt.Fprintln(w, "Reply sent")
			return nil
		},
	})
}

func newInboxArchiveCmd() *cobra.Command {
	return newMutationCommand(&mutationCommandSpec{
		use: "archive CONVERSATION_ID", short: "Archive an inbox conversation", args: cobra.ExactArgs(1), dryRunUsage: "preview without sending", confirmUsage: "confirm write operation",
		prepare: func(_ *cobra.Command, args []string) (*MutationSpec, any, error) {
			return &MutationSpec{
				Command: "inbox.archive", Level: safety.LowRiskWrite, Method: "PUT",
				Path: fmt.Sprintf("/api/v1/conversations/%s", args[0]), ResourceIDs: []string{args[0]},
				PayloadSummary: "workflow_state=archived", AuditBody: "archived",
			}, nil, nil
		},
		do: func(ctx context.Context, client *canvas.Client, _ *cobra.Command, args []string, _ any) (any, int, error) {
			if err := canvas.ArchiveConversation(ctx, client, args[0]); err != nil {
				return nil, 0, err
			}
			return nil, 200, nil
		},
		human: func(w io.Writer, _ any, _ *cobra.Command, args []string) error {
			fmt.Fprintf(w, "Conversation %s archived\n", args[0])
			return nil
		},
	})
}
