package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/thedavidweng/canvas-cli/internal/canvas"
	"github.com/thedavidweng/canvas-cli/internal/output"
	"github.com/thedavidweng/canvas-cli/internal/safety"
)

// NewAssignmentsCmd returns the `assignments` parent command with all subcommands.
func NewAssignmentsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "assignments",
		Short: "Manage assignments",
		Long:  `List, get, submit, and manage Canvas assignments.`,
	}

	cmd.AddCommand(newAssignmentsListCmd())
	cmd.AddCommand(newAssignmentsGetCmd())
	cmd.AddCommand(newAssignmentGroupsListCmd())
	cmd.AddCommand(newAssignmentsSubmitCmd())
	cmd.AddCommand(newAssignmentsUpdateCmd())

	return cmd
}

func newAssignmentsListCmd() *cobra.Command {
	return newListCommand(listCommandSpec[canvas.Assignment]{
		use: "list", short: "List assignments for a course", name: "assignments.list", plainErr: true,
		flags: []cliFlagSpec{
			stringFlag("course", "course ID (required)", ""), stringFlag("bucket", "filter by bucket (past|overdue|undated|ungraded|unsubmitted|upcoming|future)", "bucket"),
			stringFlag("sort", "sort field (due_at|name|position)", "sort"), stringFlag("order", "sort order (asc|desc)", "order"),
			stringFlag("search", "search assignments by name", "search"), stringFlag("due-before", "filter by due date before", "due_before"),
			stringFlag("due-after", "filter by due date after", "due_after"), stringFlag("published", "filter by published state (true|false)", ""),
			boolQueryFlag("include-submission", "include submission data", "include[]", "submission"),
		},
		required: []string{"course"},
		fetch:    paginatedCourseList(canvas.ListAssignments),
		transform: func(cmd *cobra.Command, items []canvas.Assignment) []canvas.Assignment {
			publishedFilter, _ := cmd.Flags().GetString("published")
			if publishedFilter == "" {
				return items
			}
			wantPublished := publishedFilter == "true"
			filtered := make([]canvas.Assignment, 0, len(items))
			for i := range items {
				if items[i].Published == wantPublished {
					filtered = append(filtered, items[i])
				}
			}
			return filtered
		},
		headers: []string{"ID", "Name", "Due At", "Points", "Published"},
		columns: []listColumnSpec[canvas.Assignment]{
			column(func(a canvas.Assignment) string { return a.ID }), column(func(a canvas.Assignment) string { return a.Name }),
			column(func(a canvas.Assignment) string {
				if a.DueAt == nil {
					return "-"
				}
				return *a.DueAt
			}),
			column(func(a canvas.Assignment) string { return formatFloat(a.PointsPossible) }),
			column(func(a canvas.Assignment) string {
				if a.Published {
					return "yes"
				}
				return "no"
			}),
		},
	})
}

func newAssignmentsGetCmd() *cobra.Command {
	return newGetCommand(getCommandSpec[canvas.Assignment]{
		use: "get ASSIGNMENT_ID", short: "Get an assignment by ID", name: "assignments.get", args: cobra.ExactArgs(1), plainErr: true,
		flags: []cliFlagSpec{stringFlag("course", "course ID (required)", "")}, required: []string{"course"},
		fetch: courseGet(canvas.GetAssignment),
		render: func(w io.Writer, assignment canvas.Assignment) error {
			fmt.Fprintf(w, "ID:        %s\nName:      %s\nCourse ID: %s\nPoints:    %s\nPublished: %v\n", assignment.ID, assignment.Name, assignment.CourseID, formatFloat(assignment.PointsPossible), assignment.Published)
			if assignment.DueAt != nil {
				fmt.Fprintf(w, "Due At:    %s\n", *assignment.DueAt)
			}
			if len(assignment.SubmissionTypes) > 0 {
				fmt.Fprintf(w, "Types:     %s\n", strings.Join(assignment.SubmissionTypes, ", "))
			}
			return nil
		},
	})
}

func newAssignmentGroupsListCmd() *cobra.Command {
	return newListCommand(listCommandSpec[canvas.AssignmentGroup]{
		use: "groups", short: "List assignment groups for a course", name: "assignments.groups", plainErr: true,
		flags: []cliFlagSpec{stringFlag("course", "course ID (required)", "")}, required: []string{"course"},
		fetch:   simpleCourseList(canvas.ListAssignmentGroups),
		headers: []string{"ID", "Name", "Position", "Weight"},
		columns: []listColumnSpec[canvas.AssignmentGroup]{
			column(func(g canvas.AssignmentGroup) string { return g.ID }), column(func(g canvas.AssignmentGroup) string { return g.Name }),
			column(func(g canvas.AssignmentGroup) string { return fmt.Sprintf("%d", g.Position) }), column(func(g canvas.AssignmentGroup) string { return formatFloat(g.GroupWeight) }),
		},
	})
}

func newAssignmentsSubmitCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "submit ASSIGNMENT_ID [BODY]",
		Short: "Submit an assignment",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd.Context())
			if cfg == nil {
				return fmt.Errorf("no config loaded")
			}

			assignmentID := args[0]
			courseID, _ := cmd.Flags().GetString("course")
			if courseID == "" {
				return fmt.Errorf("--course is required")
			}

			textBody, _ := cmd.Flags().GetString("text")
			urlFlag, _ := cmd.Flags().GetString("url")
			filePath, _ := cmd.Flags().GetString("file")
			dryRun, _ := cmd.Flags().GetBool("dry-run")
			confirm, _ := cmd.Flags().GetBool("confirm")
			jsonMode, _ := cmd.Flags().GetBool("json")

			if textBody == "" && urlFlag == "" && filePath == "" && len(args) > 1 {
				textBody = args[1]
			}

			if textBody == "" && urlFlag == "" && filePath == "" {
				return fmt.Errorf("submit requires one of: --text, --url, or --file")
			}

			var submissionType string
			switch {
			case textBody != "":
				submissionType = "online_text_entry"
			case urlFlag != "":
				submissionType = "online_url"
			case filePath != "":
				submissionType = "online_upload"
			}

			client := newClientFromCfg(cfg)

			assignment, err := canvas.GetAssignment(cmd.Context(), client, courseID, assignmentID)
			if err != nil {
				return fmt.Errorf("get assignment: %w", err)
			}

			if len(assignment.SubmissionTypes) > 0 {
				allowed := slices.Contains(assignment.SubmissionTypes, submissionType)
				if !allowed {
					return fmt.Errorf("assignment %s does not accept %s submission (allowed: %s)",
						assignmentID, submissionType, strings.Join(assignment.SubmissionTypes, ", "))
				}
			}

			sub := canvas.SubmissionRequest{
				SubmissionType: submissionType,
			}
			switch submissionType {
			case "online_text_entry":
				sub.Body = textBody
			case "online_url":
				sub.URL = urlFlag
			}

			subJSON, _ := json.Marshal(sub)

			auditPath := fmt.Sprintf("/api/v1/courses/%s/assignments/%s/submissions", courseID, assignmentID)

			spec := MutationSpec{
				Command:        "assignments.submit",
				Level:          safety.LowRiskWrite,
				Method:         "POST",
				Path:           auditPath,
				DryRun:         dryRun,
				Confirm:        confirm,
				ResourceIDs:    []string{courseID, assignmentID},
				PayloadSummary: fmt.Sprintf("type=%s body=%s", submissionType, truncateString(string(subJSON), 120)),
				AuditBody:      string(subJSON),
				Resource: map[string]string{
					"course_id":     courseID,
					"assignment_id": assignmentID,
				},
			}

			dryRunShortCircuit, err := CheckAndPreview(cfg, cmd.OutOrStdout(), &spec)
			if err != nil {
				return err
			}
			if dryRunShortCircuit {
				return nil
			}

			if submissionType == "online_upload" {
				content, err := os.ReadFile(filePath)
				if err != nil {
					return fmt.Errorf("read file %s: %w", filePath, err)
				}

				fileID, err := canvas.UploadFile(cmd.Context(), client, courseID, filePath, content)
				if err != nil {
					return fmt.Errorf("upload file: %w", err)
				}

				sub.FileIDs = []string{fileID}
			}

			result, err := canvas.SubmitAssignment(cmd.Context(), client, courseID, assignmentID, sub)
			if err != nil {
				RecordAudit(cfg, &spec, 0, false)
				return writeError(cmd.OutOrStdout(), cfg, fmt.Errorf("submit assignment: %w", err), "assignments.submit", jsonMode)
			}

			RecordAudit(cfg, &spec, 200, true)

			if jsonMode {
				env := output.NewSuccess(result, "assignments.submit", canvas.Meta{
					Profile: cfg.Profile,
					BaseURL: cfg.BaseURL,
				})
				return writeEnvelope(cmd.OutOrStdout(), cfg, &env)
			}

			fmt.Fprintf(cmd.OutOrStdout(), "Submission submitted (ID: %s, state: %s)\n",
				result.ID, result.WorkflowState)
			return nil
		},
	}
	cmd.Flags().String("course", "", "course ID (required)")
	cmd.Flags().String("text", "", "text body for online_text_entry submission")
	cmd.Flags().String("url", "", "URL for online_url submission")
	cmd.Flags().String("file", "", "file path for online_upload submission")
	cmd.Flags().Bool("json", false, "output JSON envelope")
	cmd.Flags().Bool("dry-run", false, "preview mutation without sending")
	cmd.Flags().Bool("confirm", false, "confirm write operation")
	cmd.Flags().Bool("read-only", false, "block all write operations")
	return cmd
}

func newAssignmentsUpdateCmd() *cobra.Command {
	return newMutationCommand(&mutationCommandSpec{
		use: "update ASSIGNMENT_ID", short: "Update an assignment", args: cobra.ExactArgs(1), dryRunUsage: "preview mutation without sending", confirmUsage: "confirm write operation",
		flags: []cliFlagSpec{
			stringFlag("course", "course ID (required)", ""), stringFlag("due-at", "new due date (ISO 8601 format, required)", ""),
		},
		required: []string{"course", "due-at"},
		prepare: func(cmd *cobra.Command, args []string) (*MutationSpec, any, error) {
			courseID, _ := cmd.Flags().GetString("course")
			dueAt, _ := cmd.Flags().GetString("due-at")
			payload := fmt.Sprintf(`{"assignment":{"due_at":%q}}`, dueAt)
			return &MutationSpec{
				Command: "assignments.update", Level: safety.LowRiskWrite, Method: "PUT",
				Path: fmt.Sprintf("/api/v1/courses/%s/assignments/%s", courseID, args[0]), ResourceIDs: []string{courseID, args[0]},
				PayloadSummary: fmt.Sprintf("due_at=%s", dueAt), AuditBody: payload,
			}, nil, nil
		},
		do: func(ctx context.Context, client *canvas.Client, cmd *cobra.Command, args []string, _ any) (any, int, error) {
			courseID, _ := cmd.Flags().GetString("course")
			dueAt, _ := cmd.Flags().GetString("due-at")
			_, err := canvas.UpdateAssignment(ctx, client, courseID, args[0], map[string]any{"due_at": dueAt})
			if err != nil {
				return nil, 0, err
			}
			return nil, 200, nil
		},
		human: func(w io.Writer, _ any, cmd *cobra.Command, args []string) error {
			dueAt, _ := cmd.Flags().GetString("due-at")
			fmt.Fprintf(w, "Assignment %s updated (due_at: %s)\n", args[0], dueAt)
			return nil
		},
	})
}

func formatFloat(f float64) string {
	return fmt.Sprintf("%g", f)
}
