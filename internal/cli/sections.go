package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/thedavidweng/canvas-cli/internal/canvas"
)

// NewSectionsCmd returns the `sections` parent command.
func NewSectionsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sections",
		Short: "Manage sections",
		Long:  `List and manage Canvas course sections.`,
	}

	cmd.AddCommand(newSectionsListCmd())

	return cmd
}

func newSectionsListCmd() *cobra.Command {
	return newListCommand(listCommandSpec[canvas.Section]{
		use:      "list",
		short:    "List sections for a course",
		name:     "sections.list",
		flags:    []cliFlagSpec{stringFlag("course", "course ID (required)", "")},
		required: []string{"course"},
		fetch:    simpleCourseList(canvas.ListSections),
		headers:  []string{"ID", "Name", "Course ID", "Total Students"},
		columns: []listColumnSpec[canvas.Section]{
			column(func(s canvas.Section) string { return s.ID }),
			column(func(s canvas.Section) string { return s.Name }),
			column(func(s canvas.Section) string { return s.CourseID }),
			column(func(s canvas.Section) string {
				if s.TotalStudents == nil {
					return ""
				}
				return fmt.Sprintf("%d", *s.TotalStudents)
			}),
		},
	})
}
