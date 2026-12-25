package cli

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/thedavidweng/canvas-cli/internal/canvas"
	"github.com/thedavidweng/canvas-cli/internal/output"
	"github.com/thedavidweng/canvas-cli/internal/safety"
)

// NewGradingCmd returns the `grade` parent command.
func NewGradingCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "grade",
		Short: "Manage grading",
		Long:  `Set grades, add comments, and manage rubric assessments.`,
	}

	cmd.AddCommand(newGradeSetCmd())
	cmd.AddCommand(newGradeCommentCmd())
	cmd.AddCommand(newGradeRubricCmd())
	cmd.AddCommand(newGradeImportCmd())

	return cmd
}

func newGradeSetCmd() *cobra.Command {
	return newMutationCommand(&mutationCommandSpec{
		use: "set", short: "Set a grade for a submission", json: true, dryRunUsage: "preview without sending", confirmUsage: "confirm write operation",
		flags: []cliFlagSpec{
			stringFlag("course", "course ID (required)", ""), stringFlag("assignment", "assignment ID (required)", ""), stringFlag("user", "user ID (required)", ""),
			stringFlag("score", "grade score (required)", ""),
		},
		required: []string{"course", "assignment", "user", "score"},
		prepare: func(cmd *cobra.Command, _ []string) (*MutationSpec, any, error) {
			courseID, _ := cmd.Flags().GetString("course")
			assignmentID, _ := cmd.Flags().GetString("assignment")
			userID, _ := cmd.Flags().GetString("user")
			score, _ := cmd.Flags().GetString("score")
			payload := fmt.Sprintf(`{"submission":{"posted_grade":%q}}`, score)
			return &MutationSpec{
				Command: "grade.set", Level: safety.HighRiskWrite, Method: "PUT",
				Path:        fmt.Sprintf("/api/v1/courses/%s/assignments/%s/submissions/%s", courseID, assignmentID, userID),
				ResourceIDs: []string{courseID, assignmentID, userID}, PayloadSummary: payload, AuditBody: payload,
			}, nil, nil
		},
		do: func(ctx context.Context, client *canvas.Client, cmd *cobra.Command, _ []string, _ any) (any, int, error) {
			courseID, _ := cmd.Flags().GetString("course")
			assignmentID, _ := cmd.Flags().GetString("assignment")
			userID, _ := cmd.Flags().GetString("user")
			score, _ := cmd.Flags().GetString("score")
			sub, err := canvas.SetGrade(ctx, client, courseID, assignmentID, userID, score)
			if err != nil {
				return nil, 0, err
			}
			return sub, 200, nil
		},
		human: func(w io.Writer, _ any, cmd *cobra.Command, _ []string) error {
			assignmentID, _ := cmd.Flags().GetString("assignment")
			userID, _ := cmd.Flags().GetString("user")
			score, _ := cmd.Flags().GetString("score")
			fmt.Fprintf(w, "Grade set to %s for user %s on assignment %s\n", score, userID, assignmentID)
			return nil
		},
	})
}

func newGradeCommentCmd() *cobra.Command {
	return newMutationCommand(&mutationCommandSpec{
		use: "comment", short: "Add a comment to a submission", json: true, dryRunUsage: "preview without sending", confirmUsage: "confirm write operation",
		flags: []cliFlagSpec{
			stringFlag("course", "course ID (required)", ""), stringFlag("assignment", "assignment ID (required)", ""), stringFlag("user", "user ID (required)", ""),
			stringFlag("comment", "comment text (required)", ""),
		},
		required: []string{"course", "assignment", "user", "comment"},
		prepare: func(cmd *cobra.Command, _ []string) (*MutationSpec, any, error) {
			courseID, _ := cmd.Flags().GetString("course")
			assignmentID, _ := cmd.Flags().GetString("assignment")
			userID, _ := cmd.Flags().GetString("user")
			comment, _ := cmd.Flags().GetString("comment")
			payload := fmt.Sprintf(`{"comment":{"text_comment":%q}}`, comment)
			return &MutationSpec{
				Command: "grade.comment", Level: safety.HighRiskWrite, Method: "PUT",
				Path:        fmt.Sprintf("/api/v1/courses/%s/assignments/%s/submissions/%s", courseID, assignmentID, userID),
				ResourceIDs: []string{courseID, assignmentID, userID}, PayloadSummary: payload, AuditBody: payload,
			}, nil, nil
		},
		do: func(ctx context.Context, client *canvas.Client, cmd *cobra.Command, _ []string, _ any) (any, int, error) {
			courseID, _ := cmd.Flags().GetString("course")
			assignmentID, _ := cmd.Flags().GetString("assignment")
			userID, _ := cmd.Flags().GetString("user")
			comment, _ := cmd.Flags().GetString("comment")
			sub, err := canvas.AddComment(ctx, client, courseID, assignmentID, userID, comment)
			if err != nil {
				return nil, 0, err
			}
			return sub, 200, nil
		},
		human: func(w io.Writer, _ any, cmd *cobra.Command, _ []string) error {
			assignmentID, _ := cmd.Flags().GetString("assignment")
			userID, _ := cmd.Flags().GetString("user")
			fmt.Fprintf(w, "Comment added for user %s on assignment %s\n", userID, assignmentID)
			return nil
		},
	})
}

// GradeImportResult holds the result of a CLI grade import operation.
type GradeImportResult struct {
	Total    int      `json:"total"`
	Imported int      `json:"imported"`
	Failed   int      `json:"failed"`
	Warnings []string `json:"warnings,omitempty"`
}

// gradeImportPartialFailureError is returned when some grade imports fail.
type gradeImportPartialFailureError struct {
	msg string
}

func (e *gradeImportPartialFailureError) Error() string { return e.msg }
func (e *gradeImportPartialFailureError) ExitCode() int { return output.CodePartialFailure }

func newGradeImportCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "import",
		Short: "Import grades from a CSV file",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd.Context())
			if cfg == nil {
				return fmt.Errorf("no config loaded")
			}

			courseID, _ := cmd.Flags().GetString("course")
			assignmentID, _ := cmd.Flags().GetString("assignment")
			csvPath, _ := cmd.Flags().GetString("csv")
			dryRun, _ := cmd.Flags().GetBool("dry-run")
			confirm, _ := cmd.Flags().GetBool("confirm")
			jsonMode, _ := cmd.Flags().GetBool("json")

			if courseID == "" {
				return fmt.Errorf("--course is required")
			}
			if assignmentID == "" {
				return fmt.Errorf("--assignment is required")
			}
			if csvPath == "" {
				return fmt.Errorf("--csv is required")
			}

			gradeData, err := parseGradeCSV(csvPath)
			if err != nil {
				return fmt.Errorf("parse CSV: %w", err)
			}
			if len(gradeData) == 0 {
				return fmt.Errorf("csv file contains no grade data")
			}

			path := fmt.Sprintf("/api/v1/courses/%s/assignments/%s/submissions/update_grades", courseID, assignmentID)

			var summary strings.Builder
			for uid, score := range gradeData {
				fmt.Fprintf(&summary, "  user %s -> %s\n", uid, score)
			}

			spec := MutationSpec{
				Command:        "grade.import",
				Level:          safety.HighRiskWrite,
				Method:         "POST",
				Path:           path,
				DryRun:         dryRun,
				Confirm:        confirm,
				ResourceIDs:    []string{courseID, assignmentID},
				PayloadSummary: fmt.Sprintf("%d grades:\n%s", len(gradeData), summary.String()),
				AuditBody:      "bulk import",
			}

			dryRunShortCircuit, err := CheckAndPreview(cfg, cmd.OutOrStdout(), &spec)
			if err != nil {
				return err
			}
			if dryRunShortCircuit {
				return nil
			}

			result := &GradeImportResult{Total: len(gradeData)}
			w := cmd.OutOrStdout()
			if !jsonMode {
				fmt.Fprintf(w, "warning: importing %d grades without prior --dry-run\n", len(gradeData))
			}

			client := newClientFromCfg(cfg)
			subs, err := canvas.ImportGrades(cmd.Context(), client, courseID, assignmentID, gradeData)
			if err != nil {
				result.Failed = len(gradeData)
				RecordAudit(cfg, &spec, 0, false)

				if jsonMode {
					env := output.NewError(&canvas.ErrorInfo{
						Code:     "PARTIAL_FAILURE",
						Message:  err.Error(),
						Category: "partial_failure",
					}, "grade.import")
					return writeEnvelope(cmd.OutOrStdout(), cfg, &env)
				}
				return &gradeImportPartialFailureError{msg: fmt.Sprintf("grade import failed: %v", err)}
			}

			result.Imported = len(subs)
			RecordAudit(cfg, &spec, 200, true)

			if jsonMode {
				env := output.NewSuccess(result, "grade.import", canvas.Meta{
					Profile:  cfg.Profile,
					BaseURL:  cfg.BaseURL,
					Warnings: result.Warnings,
				})
				return writeEnvelope(cmd.OutOrStdout(), cfg, &env)
			}

			fmt.Fprintf(w, "Imported %d grades for assignment %s\n", result.Imported, assignmentID)
			return nil
		},
	}
	cmd.Flags().String("course", "", "course ID (required)")
	cmd.Flags().String("assignment", "", "assignment ID (required)")
	cmd.Flags().String("csv", "", "CSV file path (required)")
	cmd.Flags().Bool("dry-run", false, "preview without sending")
	cmd.Flags().Bool("confirm", false, "confirm write operation")
	cmd.Flags().Bool("continue-on-error", false, "continue on partial failure")
	cmd.Flags().Bool("json", false, "output JSON envelope")
	return cmd
}

func newGradeRubricCmd() *cobra.Command {
	return newMutationCommand(&mutationCommandSpec{
		use: "rubric", short: "Submit a rubric assessment for a submission", json: true, dryRunUsage: "preview without sending", confirmUsage: "confirm write operation",
		flags: []cliFlagSpec{
			stringFlag("course", "course ID (required)", ""), stringFlag("assignment", "assignment ID (required)", ""), stringFlag("user", "user ID (required)", ""),
			stringFlag("rubric-json", "path to rubric assessment JSON file (required)", ""),
		},
		required: []string{"course", "assignment", "user", "rubric-json"},
		prepare: func(cmd *cobra.Command, _ []string) (*MutationSpec, any, error) {
			courseID, _ := cmd.Flags().GetString("course")
			assignmentID, _ := cmd.Flags().GetString("assignment")
			userID, _ := cmd.Flags().GetString("user")
			rubricJSONPath, _ := cmd.Flags().GetString("rubric-json")
			data, err := os.ReadFile(rubricJSONPath)
			if err != nil {
				return nil, nil, fmt.Errorf("read rubric JSON: %w", err)
			}
			var rubricAssessment map[string]any
			if err := json.Unmarshal(data, &rubricAssessment); err != nil {
				return nil, nil, fmt.Errorf("parse rubric JSON: %w", err)
			}
			summary := fmt.Sprintf("rubric assessment with %d criteria", len(rubricAssessment))
			return &MutationSpec{
				Command: "grade.rubric", Level: safety.HighRiskWrite, Method: "PUT",
				Path:        fmt.Sprintf("/api/v1/courses/%s/assignments/%s/submissions/%s", courseID, assignmentID, userID),
				ResourceIDs: []string{courseID, assignmentID, userID}, PayloadSummary: summary, AuditBody: summary,
			}, rubricAssessment, nil
		},
		do: func(ctx context.Context, client *canvas.Client, cmd *cobra.Command, _ []string, state any) (any, int, error) {
			courseID, _ := cmd.Flags().GetString("course")
			assignmentID, _ := cmd.Flags().GetString("assignment")
			userID, _ := cmd.Flags().GetString("user")
			rubricAssessment, ok := state.(map[string]any)
			if !ok {
				return nil, 0, fmt.Errorf("invalid rubric assessment state")
			}
			sub, err := canvas.GradeRubric(ctx, client, courseID, assignmentID, userID, rubricAssessment)
			if err != nil {
				return nil, 0, err
			}
			return sub, 200, nil
		},
		human: func(w io.Writer, _ any, cmd *cobra.Command, _ []string) error {
			assignmentID, _ := cmd.Flags().GetString("assignment")
			userID, _ := cmd.Flags().GetString("user")
			fmt.Fprintf(w, "Rubric assessment submitted for user %s on assignment %s\n", userID, assignmentID)
			return nil
		},
	})
}

func parseGradeCSV(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open CSV: %w", err)
	}
	defer f.Close()

	reader := csv.NewReader(f)
	records, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("read CSV: %w", err)
	}

	if len(records) < 2 {
		return nil, fmt.Errorf("csv must have a header row and at least one data row")
	}

	header := records[0]
	userIDIdx := -1
	scoreIdx := -1
	for i, col := range header {
		switch strings.TrimSpace(strings.ToLower(col)) {
		case "user_id":
			userIDIdx = i
		case "score":
			scoreIdx = i
		}
	}
	if userIDIdx == -1 {
		return nil, fmt.Errorf("csv missing 'user_id' column")
	}
	if scoreIdx == -1 {
		return nil, fmt.Errorf("csv missing 'score' column")
	}

	gradeData := make(map[string]string)
	for _, row := range records[1:] {
		if len(row) <= userIDIdx || len(row) <= scoreIdx {
			continue
		}
		uid := strings.TrimSpace(row[userIDIdx])
		score := strings.TrimSpace(row[scoreIdx])
		if uid != "" && score != "" {
			gradeData[uid] = score
		}
	}

	return gradeData, nil
}
