package cli

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"

	"github.com/spf13/cobra"

	"github.com/thedavidweng/canvas-cli/internal/canvas"
	"github.com/thedavidweng/canvas-cli/internal/safety"
)

// NewDiscussionsCmd returns the `discussions` parent command.
func NewDiscussionsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "discussions",
		Short: "Manage discussions",
		Long:  `List, get, and manage Canvas discussion topics.`,
	}

	cmd.AddCommand(newDiscussionsListCmd())
	cmd.AddCommand(newDiscussionsGetCmd())
	cmd.AddCommand(newDiscussionsEntriesCmd())
	cmd.AddCommand(newDiscussionsReplyCmd())
	cmd.AddCommand(newDiscussionsReplyEntryCmd())
	cmd.AddCommand(newDiscussionsCreateCmd())

	return cmd
}

func newDiscussionsListCmd() *cobra.Command {
	return newListCommand(listCommandSpec[canvas.DiscussionTopic]{
		use: "list", short: "List discussion topics for a course", name: "discussions.list",
		flags: []cliFlagSpec{stringFlag("course", "course ID (required)", "")}, required: []string{"course"},
		fetch: paginatedCourseList(canvas.ListDiscussions),
		columns: []listColumnSpec[canvas.DiscussionTopic]{
			column(func(d canvas.DiscussionTopic) string { return d.ID }), column(func(d canvas.DiscussionTopic) string { return d.Title }),
		},
	})
}

func newDiscussionsGetCmd() *cobra.Command {
	return newGetCommand(getCommandSpec[canvas.DiscussionTopic]{
		use: "get DISCUSSION_ID", short: "Get a single discussion topic", name: "discussions.get", args: cobra.ExactArgs(1),
		flags: []cliFlagSpec{stringFlag("course", "course ID (required)", "")}, required: []string{"course"},
		fetch: courseGet(canvas.GetDiscussion),
		render: func(w io.Writer, topic canvas.DiscussionTopic) error {
			fmt.Fprintf(w, "ID:    %s\nTitle: %s\n", topic.ID, topic.Title)
			if topic.Message != "" {
				fmt.Fprintf(w, "Message: %s\n", topic.Message)
			}
			return nil
		},
	})
}

func newDiscussionsEntriesCmd() *cobra.Command {
	return newListCommand(listCommandSpec[canvas.DiscussionEntry]{
		use: "entries DISCUSSION_ID", short: "List entries (replies) for a discussion topic", name: "discussions.entries", args: cobra.ExactArgs(1),
		flags: []cliFlagSpec{stringFlag("course", "course ID (required)", "")}, required: []string{"course"},
		fetch: func(ctx context.Context, client *canvas.Client, cmd *cobra.Command, args []string, query url.Values) ([]canvas.DiscussionEntry, error) {
			courseID, _ := cmd.Flags().GetString("course")
			items, _, err := canvas.ListDiscussionEntries(ctx, client, courseID, args[0], query)
			return items, err
		},
		columns: []listColumnSpec[canvas.DiscussionEntry]{
			column(func(e canvas.DiscussionEntry) string { return e.ID }),
			column(func(e canvas.DiscussionEntry) string {
				if e.UserName != "" {
					return e.UserName
				}
				return e.UserID
			}),
			column(func(e canvas.DiscussionEntry) string { return e.Message }),
		},
	})
}

func newDiscussionsReplyCmd() *cobra.Command {
	return newDiscussionReplyCommand(false)
}

func newDiscussionsReplyEntryCmd() *cobra.Command {
	return newDiscussionReplyCommand(true)
}

func newDiscussionReplyCommand(toEntry bool) *cobra.Command {
	use, short := "reply", "Reply to a discussion topic"
	flags := []cliFlagSpec{
		stringFlag("course", "course ID (required)", ""), stringFlag("did", "discussion topic ID (required)", ""),
	}
	required := []string{"course", "did"}
	if toEntry {
		use, short = "reply-entry", "Reply to a discussion entry"
		flags = append(flags, stringFlag("entry", "entry ID to reply to (required)", ""))
		required = append(required, "entry")
	}
	flags = append(flags, stringFlag("message", "reply message body (required)", ""))
	required = append(required, "message")

	return newMutationCommand(&mutationCommandSpec{
		use: use, short: short, dryRunUsage: "preview without sending", confirmUsage: "confirm write operation",
		flags: flags, required: required,
		prepare: func(cmd *cobra.Command, _ []string) (*MutationSpec, any, error) {
			courseID, _ := cmd.Flags().GetString("course")
			did, _ := cmd.Flags().GetString("did")
			message, _ := cmd.Flags().GetString("message")
			ids := []string{courseID, did}
			path := fmt.Sprintf("/api/v1/courses/%s/discussion_topics/%s/entries", courseID, did)
			command := "discussions.reply"
			if toEntry {
				entryID, _ := cmd.Flags().GetString("entry")
				ids = append(ids, entryID)
				path = fmt.Sprintf("%s/%s/replies", path, entryID)
				command = "discussions.reply-entry"
			}
			return &MutationSpec{
				Command: command, Level: safety.LowRiskWrite, Method: "POST", Path: path, ResourceIDs: ids,
				PayloadSummary: fmt.Sprintf(`{"message":%q}`, message), AuditBody: message,
			}, nil, nil
		},
		do: func(ctx context.Context, client *canvas.Client, cmd *cobra.Command, _ []string, _ any) (any, int, error) {
			courseID, _ := cmd.Flags().GetString("course")
			did, _ := cmd.Flags().GetString("did")
			message, _ := cmd.Flags().GetString("message")
			var entry canvas.DiscussionEntry
			var err error
			if toEntry {
				entryID, _ := cmd.Flags().GetString("entry")
				entry, err = canvas.ReplyToEntry(ctx, client, courseID, did, entryID, message)
			} else {
				entry, err = canvas.ReplyToDiscussion(ctx, client, courseID, did, message)
			}
			if err != nil {
				return nil, 0, err
			}
			return &entry, 200, nil
		},
		human: func(w io.Writer, data any, _ *cobra.Command, _ []string) error {
			entry, _ := data.(*canvas.DiscussionEntry)
			fmt.Fprintf(w, "Reply posted (entry %s)\n", entry.ID)
			return nil
		},
	})
}

func newDiscussionsCreateCmd() *cobra.Command {
	return newMutationCommand(&mutationCommandSpec{
		use: "create", short: "Create a discussion topic for a course", dryRunUsage: "preview mutation without sending", confirmUsage: "confirm write operation",
		flags: []cliFlagSpec{
			stringFlag("course", "course ID (required)", ""), stringFlag("title", "discussion title (required)", ""), stringFlag("body-file", "path to file with discussion body (required)", ""),
		},
		required: []string{"course", "title", "body-file"},
		prepare: func(cmd *cobra.Command, _ []string) (*MutationSpec, any, error) {
			courseID, _ := cmd.Flags().GetString("course")
			title, _ := cmd.Flags().GetString("title")
			bodyFile, _ := cmd.Flags().GetString("body-file")
			body, err := os.ReadFile(bodyFile)
			if err != nil {
				return nil, nil, fmt.Errorf("read body file: %w", err)
			}
			return &MutationSpec{
				Command: "discussions.create", Level: safety.LowRiskWrite, Method: "POST",
				Path: fmt.Sprintf("/api/v1/courses/%s/discussion_topics", courseID), ResourceIDs: []string{courseID},
				PayloadSummary: fmt.Sprintf("title=%q body=%s", title, truncateString(string(body), 120)), AuditBody: string(body),
			}, body, nil
		},
		do: func(ctx context.Context, client *canvas.Client, cmd *cobra.Command, _ []string, state any) (any, int, error) {
			courseID, _ := cmd.Flags().GetString("course")
			title, _ := cmd.Flags().GetString("title")
			body, _ := state.([]byte)
			topic, err := canvas.CreateDiscussion(ctx, client, courseID, title, string(body))
			if err != nil {
				return nil, 0, err
			}
			return &topic, 200, nil
		},
		human: func(w io.Writer, data any, _ *cobra.Command, _ []string) error {
			topic, _ := data.(*canvas.DiscussionTopic)
			fmt.Fprintf(w, "Discussion created (ID: %s, title: %s)\n", topic.ID, topic.Title)
			return nil
		},
	})
}
