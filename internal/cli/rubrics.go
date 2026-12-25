package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/thedavidweng/canvas-cli/internal/canvas"
)

// NewRubricsCmd returns the `rubrics` parent command.
func NewRubricsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rubrics",
		Short: "Manage rubrics",
		Long:  `List and manage Canvas rubrics.`,
	}

	cmd.AddCommand(newRubricsListCmd())

	return cmd
}

func newRubricsListCmd() *cobra.Command {
	return newListCommand(listCommandSpec[canvas.Rubric]{
		use:      "list",
		short:    "List rubrics for a course",
		name:     "rubrics.list",
		flags:    []cliFlagSpec{stringFlag("course", "course ID (required)", "")},
		required: []string{"course"},
		fetch:    simpleCourseList(canvas.ListRubrics),
		headers:  []string{"ID", "Title", "Points Possible"},
		columns: []listColumnSpec[canvas.Rubric]{
			column(func(r canvas.Rubric) string { return r.ID }),
			column(func(r canvas.Rubric) string { return r.Title }),
			column(func(r canvas.Rubric) string { return fmt.Sprintf("%.0f", r.PointsPossible) }),
		},
	})
}
