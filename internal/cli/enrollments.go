package cli

import (
	"context"
	"fmt"
	"net/url"

	"github.com/spf13/cobra"

	"github.com/thedavidweng/canvas-cli/internal/canvas"
)

// NewEnrollmentsCmd returns the `enrollments` parent command.
func NewEnrollmentsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "enrollments",
		Short: "Manage enrollments",
		Long:  `List and manage Canvas course enrollments.`,
	}

	cmd.AddCommand(newEnrollmentsListCmd())

	return cmd
}

func newEnrollmentsListCmd() *cobra.Command {
	return newListCommand(listCommandSpec[canvas.Enrollment]{
		use:      "list",
		short:    "List enrollments for a course",
		name:     "enrollments.list",
		flags:    []cliFlagSpec{stringFlag("course", "course ID (required)", "")},
		required: []string{"course"},
		fetch: func(ctx context.Context, client *canvas.Client, cmd *cobra.Command, _ []string, _ url.Values) ([]canvas.Enrollment, error) {
			courseID, _ := cmd.Flags().GetString("course")
			enrollments, _, err := canvas.ListEnrollments(ctx, client, courseID, &canvas.RequestOptions{})
			return enrollments, err
		},
		headers: []string{"Name", "Role", "Current Score", "Current Grade"},
		columns: []listColumnSpec[canvas.Enrollment]{
			column(func(e canvas.Enrollment) string {
				if e.User == nil {
					return ""
				}
				return e.User.Name
			}),
			column(func(e canvas.Enrollment) string { return e.Role }),
			column(func(e canvas.Enrollment) string {
				if e.Grades == nil || e.Grades.CurrentScore == nil {
					return ""
				}
				return fmt.Sprintf("%.1f", *e.Grades.CurrentScore)
			}),
			column(func(e canvas.Enrollment) string {
				if e.Grades == nil || e.Grades.CurrentGrade == nil {
					return ""
				}
				return *e.Grades.CurrentGrade
			}),
		},
	})
}
