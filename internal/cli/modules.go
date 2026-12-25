package cli

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/spf13/cobra"

	"github.com/thedavidweng/canvas-cli/internal/canvas"
	"github.com/thedavidweng/canvas-cli/internal/safety"
)

// NewModulesCmd returns the `modules` parent command with all subcommands.
func NewModulesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "modules",
		Short: "Manage course modules",
		Long:  `List, get, and manage Canvas course modules and module items.`,
	}

	cmd.AddCommand(newModulesListCmd())
	cmd.AddCommand(newModulesGetCmd())
	cmd.AddCommand(newModulesItemsCmd())
	cmd.AddCommand(newModulesItemCmd())
	cmd.AddCommand(newModulesPublishCmd())
	cmd.AddCommand(newModulesUnpublishCmd())

	return cmd
}

func newModulesListCmd() *cobra.Command {
	return newListCommand(listCommandSpec[canvas.Module]{
		use:      "list",
		short:    "List modules for a course",
		name:     "modules.list",
		flags:    []cliFlagSpec{stringFlag("course", "course ID (required)", "")},
		required: []string{"course"},
		fetch:    paginatedCourseList(canvas.ListModules),
		headers:  []string{"ID", "Name", "Position", "Published", "Items"},
		columns: []listColumnSpec[canvas.Module]{
			column(func(m canvas.Module) string { return m.ID }),
			column(func(m canvas.Module) string { return m.Name }),
			column(func(m canvas.Module) string { return fmt.Sprintf("%d", m.Position) }),
			column(func(m canvas.Module) string {
				if m.Published {
					return "yes"
				}
				return "no"
			}),
			column(func(m canvas.Module) string { return fmt.Sprintf("%d", m.ItemsCount) }),
		},
	})
}

func newModulesGetCmd() *cobra.Command {
	return newGetCommand(getCommandSpec[canvas.Module]{
		use:      "get MODULE_ID",
		short:    "Get a module by ID",
		name:     "modules.get",
		args:     cobra.ExactArgs(1),
		flags:    []cliFlagSpec{stringFlag("course", "course ID (required)", "")},
		required: []string{"course"},
		fetch:    courseGet(canvas.GetModule),
		render: func(w io.Writer, mod canvas.Module) error {
			fmt.Fprintf(w, "ID:        %s\n", mod.ID)
			fmt.Fprintf(w, "Name:      %s\n", mod.Name)
			fmt.Fprintf(w, "Position:  %d\n", mod.Position)
			fmt.Fprintf(w, "Published: %v\n", mod.Published)
			fmt.Fprintf(w, "Items:     %d\n", mod.ItemsCount)
			return nil
		},
	})
}

func newModulesItemsCmd() *cobra.Command {
	return newListCommand(listCommandSpec[canvas.ModuleItem]{
		use:   "items",
		short: "List items in a module",
		name:  "modules.items",
		flags: []cliFlagSpec{
			stringFlag("course", "course ID (required)", ""),
			stringFlag("module", "module ID (required)", ""),
		},
		required: []string{"course", "module"},
		fetch: func(ctx context.Context, client *canvas.Client, cmd *cobra.Command, _ []string, query url.Values) ([]canvas.ModuleItem, error) {
			courseID, _ := cmd.Flags().GetString("course")
			moduleID, _ := cmd.Flags().GetString("module")
			items, _, err := canvas.ListModuleItems(ctx, client, courseID, moduleID, query)
			return items, err
		},
		headers: []string{"ID", "Title", "Type", "Position"},
		columns: []listColumnSpec[canvas.ModuleItem]{
			column(func(item canvas.ModuleItem) string { return item.ID }),
			column(func(item canvas.ModuleItem) string { return item.Title }),
			column(func(item canvas.ModuleItem) string { return item.Type }),
			column(func(item canvas.ModuleItem) string { return fmt.Sprintf("%d", item.Position) }),
		},
	})
}

func newModulesItemCmd() *cobra.Command {
	return newGetCommand(getCommandSpec[canvas.ModuleItem]{
		use:   "item ITEM_ID",
		short: "Get a module item by ID",
		name:  "modules.item",
		args:  cobra.ExactArgs(1),
		flags: []cliFlagSpec{
			stringFlag("course", "course ID (required)", ""),
			stringFlag("module", "module ID (required)", ""),
		},
		required: []string{"course", "module"},
		fetch: func(ctx context.Context, client *canvas.Client, cmd *cobra.Command, args []string) (canvas.ModuleItem, error) {
			courseID, _ := cmd.Flags().GetString("course")
			moduleID, _ := cmd.Flags().GetString("module")
			return canvas.GetModuleItem(ctx, client, courseID, moduleID, args[0])
		},
		render: func(w io.Writer, item canvas.ModuleItem) error {
			fmt.Fprintf(w, "ID:         %s\nTitle:      %s\nType:       %s\nPosition:   %d\nContentID:  %s\nHTMLURL:    %s\n", item.ID, item.Title, item.Type, item.Position, item.ContentID, item.HTMLURL)
			published := "n/a"
			if item.Published != nil {
				if *item.Published {
					published = "yes"
				} else {
					published = "no"
				}
			}
			fmt.Fprintf(w, "Published:  %s\n", published)
			return nil
		},
	})
}

func newModulesPublishCmd() *cobra.Command {
	return newModulePublishCommand(true)
}

func newModulesUnpublishCmd() *cobra.Command {
	return newModulePublishCommand(false)
}

func newModulePublishCommand(published bool) *cobra.Command {
	verb := map[bool]string{true: "publish", false: "unpublish"}[published]
	action := verb + "ed"
	return newMutationCommand(&mutationCommandSpec{
		use: verb + " MODULE_ID", short: strings.ToUpper(verb[:1]) + verb[1:] + " a module", args: cobra.ExactArgs(1),
		dryRunUsage: "preview mutation without sending", confirmUsage: "confirm write operation",
		flags: []cliFlagSpec{stringFlag("course", "course ID (required)", "")}, required: []string{"course"},
		prepare: func(cmd *cobra.Command, args []string) (*MutationSpec, any, error) {
			courseID, _ := cmd.Flags().GetString("course")
			payload := fmt.Sprintf(`{"module":{"published":%v}}`, published)
			return &MutationSpec{
				Command: "modules." + action, Level: safety.LowRiskWrite, Method: "PUT",
				Path: fmt.Sprintf("/api/v1/courses/%s/modules/%s", courseID, args[0]), ResourceIDs: []string{courseID, args[0]},
				PayloadSummary: fmt.Sprintf("published=%v", published), AuditBody: payload,
			}, nil, nil
		},
		do: func(ctx context.Context, client *canvas.Client, cmd *cobra.Command, args []string, _ any) (any, int, error) {
			courseID, _ := cmd.Flags().GetString("course")
			_, err := canvas.PublishModule(ctx, client, courseID, args[0], published)
			if err != nil {
				return nil, 0, err
			}
			return nil, 200, nil
		},
		human: func(w io.Writer, _ any, _ *cobra.Command, args []string) error {
			fmt.Fprintf(w, "Module %s %s\n", args[0], action)
			return nil
		},
	})
}
