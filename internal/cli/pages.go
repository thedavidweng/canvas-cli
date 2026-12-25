package cli

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/thedavidweng/canvas-cli/internal/canvas"
	"github.com/thedavidweng/canvas-cli/internal/safety"
)

// NewPagesCmd returns the `pages` parent command.
func NewPagesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "pages",
		Short: "Manage wiki pages",
		Long:  `List, get, and update Canvas wiki pages.`,
	}

	cmd.AddCommand(newPagesListCmd())
	cmd.AddCommand(newPagesGetCmd())
	cmd.AddCommand(newPagesUpdateCmd())

	return cmd
}

func newPagesListCmd() *cobra.Command {
	return newListCommand(listCommandSpec[canvas.Page]{
		use: "list", short: "List wiki pages for a course", name: "pages.list",
		flags: []cliFlagSpec{stringFlag("course", "course ID (required)", "")}, required: []string{"course"},
		fetch: paginatedCourseList(canvas.ListPages),
		columns: []listColumnSpec[canvas.Page]{
			column(func(p canvas.Page) string { return p.URL }), column(func(p canvas.Page) string { return p.Title }),
		},
	})
}

func newPagesGetCmd() *cobra.Command {
	return newGetCommand(getCommandSpec[canvas.Page]{
		use: "get PAGE_URL", short: "Get a single wiki page with body", name: "pages.get", args: cobra.ExactArgs(1),
		flags: []cliFlagSpec{stringFlag("course", "course ID (required)", "")}, required: []string{"course"},
		fetch: courseGet(canvas.GetPage),
		render: func(w io.Writer, page canvas.Page) error {
			fmt.Fprintf(w, "URL:   %s\nTitle: %s\n", page.URL, page.Title)
			if page.Body != "" {
				fmt.Fprintf(w, "Body:\n%s\n", page.Body)
			}
			return nil
		},
	})
}

func newPagesUpdateCmd() *cobra.Command {
	return newMutationCommand(&mutationCommandSpec{
		use: "update PAGE_URL", short: "Update a wiki page", args: cobra.ExactArgs(1), dryRunUsage: "preview mutation without sending", confirmUsage: "confirm write operation",
		flags: []cliFlagSpec{
			stringFlag("course", "course ID (required)", ""), stringFlag("body-file", "path to file with page body (required)", ""),
		},
		required: []string{"course", "body-file"},
		prepare: func(cmd *cobra.Command, args []string) (*MutationSpec, any, error) {
			courseID, _ := cmd.Flags().GetString("course")
			bodyFile, _ := cmd.Flags().GetString("body-file")
			body, err := os.ReadFile(bodyFile)
			if err != nil {
				return nil, nil, fmt.Errorf("read body file: %w", err)
			}
			return &MutationSpec{
				Command: "pages.update", Level: safety.LowRiskWrite, Method: "PUT",
				Path: fmt.Sprintf("/api/v1/courses/%s/pages/%s", courseID, args[0]), ResourceIDs: []string{courseID, args[0]},
				PayloadSummary: fmt.Sprintf("body=%s", truncateString(string(body), 120)), AuditBody: string(body),
			}, string(body), nil
		},
		do: func(ctx context.Context, client *canvas.Client, cmd *cobra.Command, args []string, state any) (any, int, error) {
			courseID, _ := cmd.Flags().GetString("course")
			body, ok := state.(string)
			if !ok {
				return nil, 0, fmt.Errorf("invalid page body state")
			}
			_, err := canvas.UpdatePage(ctx, client, courseID, args[0], map[string]any{"body": body})
			if err != nil {
				return nil, 0, err
			}
			return nil, 200, nil
		},
		human: func(w io.Writer, _ any, _ *cobra.Command, args []string) error {
			fmt.Fprintf(w, "Page %s updated\n", args[0])
			return nil
		},
	})
}
