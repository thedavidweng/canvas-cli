package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/thedavidweng/canvas-cli/internal/canvas"
)

// splitCSV splits a comma-separated string into trimmed, non-empty parts.
func splitCSV(s string) []string {
	var parts []string
	for p := range strings.SplitSeq(s, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			parts = append(parts, p)
		}
	}
	return parts
}

// NewCoursesCmd returns the `courses` parent command with all subcommands.
func NewCoursesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "courses",
		Short: "Manage courses",
		Long:  `List, get, and manage Canvas courses.`,
	}

	cmd.AddCommand(newCoursesListCmd())
	cmd.AddCommand(newCoursesGetCmd())
	cmd.AddCommand(newCoursesTabsCmd())
	cmd.AddCommand(newCoursesExportContextCmd())
	cmd.AddCommand(newCoursesExportCmd())
	cmd.AddCommand(newCoursesExportsCmd())

	return cmd
}

// newCoursesListCmd returns `courses list`.
func newCoursesListCmd() *cobra.Command {
	return newListCommand(listCommandSpec[canvas.Course]{
		use: "list", short: "List courses", name: "courses.list",
		flags: []cliFlagSpec{
			stringFlag("enrollment-state", "filter by enrollment state (active|invited_or_pending|completed)", "enrollment_state"),
			stringFlag("enrollment-type", "filter by enrollment type (teacher|student|ta|observer|designer)", "enrollment_type"),
			stringFlag("state", "filter by state (available|completed|unpublished)", "state"),
			csvFlag("include", "include additional fields (comma-separated)", "include[]"),
			stringFlag("search", "search courses by name", "search"),
		},
		fetch:   paginatedList(canvas.ListCourses),
		headers: []string{"ID", "Name", "Code", "State"},
		columns: []listColumnSpec[canvas.Course]{
			column(func(c canvas.Course) string { return c.ID }), column(func(c canvas.Course) string { return c.Name }),
			column(func(c canvas.Course) string { return c.CourseCode }), column(func(c canvas.Course) string { return c.WorkflowState }),
		},
	})
}

func newCoursesGetCmd() *cobra.Command {
	return newGetCommand(getCommandSpec[canvas.Course]{
		use: "get COURSE_ID", short: "Get a course by ID", name: "courses.get", args: cobra.ExactArgs(1),
		fetch: func(ctx context.Context, client *canvas.Client, _ *cobra.Command, args []string) (canvas.Course, error) {
			return canvas.GetCourse(ctx, client, args[0], nil)
		},
		render: func(w io.Writer, course canvas.Course) error {
			fmt.Fprintf(w, "ID:    %s\nName:  %s\nCode:  %s\nState: %s\n", course.ID, course.Name, course.CourseCode, course.WorkflowState)
			if course.Term != nil {
				fmt.Fprintf(w, "Term:  %s\n", course.Term.Name)
			}
			return nil
		},
	})
}

func newCoursesTabsCmd() *cobra.Command {
	return newListCommand(listCommandSpec[canvas.Tab]{
		use: "tabs", short: "List course tabs", name: "courses.tabs",
		flags: []cliFlagSpec{stringFlag("course", "course ID (required)", "")}, required: []string{"course"},
		fetch:   simpleCourseList(canvas.ListCourseTabs),
		headers: []string{"ID", "Label", "Type", "Position"},
		columns: []listColumnSpec[canvas.Tab]{
			column(func(t canvas.Tab) string { return t.ID }), column(func(t canvas.Tab) string { return t.Label }),
			column(func(t canvas.Tab) string { return t.Type }), column(func(t canvas.Tab) string { return fmt.Sprintf("%d", t.Position) }),
		},
	})
}
