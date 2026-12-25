package cli

import (
	"context"
	"net/url"

	"github.com/spf13/cobra"

	"github.com/thedavidweng/canvas-cli/internal/canvas"
)

// NewUsersCmd returns the `users` parent command.
func NewUsersCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "users",
		Short: "Manage users",
		Long:  `List and manage Canvas users.`,
	}

	cmd.AddCommand(newUsersListCmd())

	return cmd
}

func newUsersListCmd() *cobra.Command {
	return newListCommand(listCommandSpec[canvas.User]{
		use:   "list",
		short: "List users in a course",
		name:  "users.list",
		flags: []cliFlagSpec{
			stringFlag("course", "course ID (required)", ""),
			stringFlag("enrollment-type", "filter by enrollment type (student|teacher|ta|observer|designer)", "enrollment_type[]"),
		},
		required: []string{"course"},
		fetch: func(ctx context.Context, client *canvas.Client, cmd *cobra.Command, _ []string, query url.Values) ([]canvas.User, error) {
			courseID, _ := cmd.Flags().GetString("course")
			users, _, err := canvas.ListUsers(ctx, client, courseID, &canvas.RequestOptions{Query: query})
			return users, err
		},
		headers: []string{"ID", "Name", "Login ID"},
		columns: []listColumnSpec[canvas.User]{
			column(func(u canvas.User) string { return u.ID }),
			column(func(u canvas.User) string { return u.Name }),
			column(func(u canvas.User) string { return u.LoginID }),
		},
	})
}
