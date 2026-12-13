package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/spf13/cobra"

	"github.com/thedavidweng/canvas-cli/internal/canvas"
	"github.com/thedavidweng/canvas-cli/internal/output"
	"github.com/thedavidweng/canvas-cli/internal/safety"
)

type DownloadResult struct {
	Total        int    `json:"total"`
	Downloaded   int    `json:"downloaded"`
	Failed       int    `json:"failed"`
	ManifestPath string `json:"manifest_path"`
}

type DownloadOptions struct {
	NoOverwrite bool
	Concurrency int
}

type PartialFailureError struct {
	Result *DownloadResult
	Errors []error
}

func (e *PartialFailureError) Error() string {
	return fmt.Sprintf("%d of %d downloads failed", e.Result.Failed, e.Result.Total)
}

func (e *PartialFailureError) ExitCode() int {
	return output.CodePartialFailure
}

type ManifestEntry struct {
	SubmissionID   string `json:"submission_id"`
	UserID         string `json:"user_id"`
	UserName       string `json:"user_name"`
	SortableName   string `json:"sortable_name"`
	AttachmentID   string `json:"attachment_id"`
	Filename       string `json:"filename"`
	OriginalURL    string `json:"original_url"`
	LocalPath      string `json:"local_path"`
	Size           int64  `json:"size"`
	DownloadStatus string `json:"download_status"`
	Error          string `json:"error,omitempty"`
}

func NewSubmissionsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "submissions",
		Short: "Manage submissions",
		Long:  `List, get, download, and comment on Canvas submissions.`,
	}

	cmd.AddCommand(newSubmissionsListCmd())
	cmd.AddCommand(newSubmissionsGetCmd())
	cmd.AddCommand(newSubmissionsDownloadCmd())
	cmd.AddCommand(newSubmissionsCommentCmd())

	return cmd
}

func newSubmissionsListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List submissions for an assignment",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := getClientFromContext(cmd.Context())
			if err != nil {
				return err
			}
			cfg := GetConfig(cmd.Context())
			jsonMode := isJSONMode(cmd)

			courseID, _ := cmd.Flags().GetString("course")
			assignmentID, _ := cmd.Flags().GetString("assignment")
			if courseID == "" {
				return fmt.Errorf("--course is required")
			}
			if assignmentID == "" {
				return fmt.Errorf("--assignment is required")
			}

			submissions, _, err := canvas.ListSubmissions(cmd.Context(), client, courseID, assignmentID, &canvas.RequestOptions{})
			if err != nil {
				return writeError(cmd.OutOrStdout(), cfg, err, "submissions.list", jsonMode)
			}

			return writeOutput(cmd.OutOrStdout(), cfg, submissions, "submissions.list", jsonMode, func(w io.Writer) error {
				for i := range submissions {
					sub := &submissions[i]
					userName := ""
					if sub.User != nil {
						userName = sub.User.Name
					}
					scoreStr := ""
					if sub.Score != nil {
						scoreStr = fmt.Sprintf("%g", *sub.Score)
					}
					submittedStr := ""
					if sub.SubmittedAt != nil {
						submittedStr = *sub.SubmittedAt
					}
					fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", sub.ID, userName, sub.WorkflowState, scoreStr, submittedStr)
				}
				return nil
			})
		},
	}
	cmd.Flags().String("course", "", "course ID (required)")
	cmd.Flags().String("assignment", "", "assignment ID (required)")
	cmd.Flags().Bool("json", false, "output JSON envelope")
	return cmd
}

func newSubmissionsGetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "get",
		Short: "Get a submission for a specific user and assignment",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := getClientFromContext(cmd.Context())
			if err != nil {
				return err
			}
			cfg := GetConfig(cmd.Context())
			jsonMode := isJSONMode(cmd)

			courseID, _ := cmd.Flags().GetString("course")
			assignmentID, _ := cmd.Flags().GetString("assignment")
			userID, _ := cmd.Flags().GetString("user")
			if courseID == "" {
				return fmt.Errorf("--course is required")
			}
			if assignmentID == "" {
				return fmt.Errorf("--assignment is required")
			}
			if userID == "" {
				return fmt.Errorf("--user is required")
			}

			sub, err := canvas.GetSubmission(cmd.Context(), client, courseID, assignmentID, userID)
			if err != nil {
				return writeError(cmd.OutOrStdout(), cfg, err, "submissions.get", jsonMode)
			}

			return writeOutput(cmd.OutOrStdout(), cfg, sub, "submissions.get", jsonMode, func(w io.Writer) error {
				fmt.Fprintf(w, "ID:             %s\n", sub.ID)
				fmt.Fprintf(w, "User ID:        %s\n", sub.UserID)
				fmt.Fprintf(w, "Assignment ID:  %s\n", sub.AssignmentID)
				fmt.Fprintf(w, "State:          %s\n", sub.WorkflowState)
				if sub.SubmittedAt != nil {
					fmt.Fprintf(w, "Submitted At:   %s\n", *sub.SubmittedAt)
				}
				if sub.Score != nil {
					fmt.Fprintf(w, "Score:          %g\n", *sub.Score)
				}
				if sub.Grade != nil {
					fmt.Fprintf(w, "Grade:          %s\n", *sub.Grade)
				}
				fmt.Fprintf(w, "Late:           %t\n", sub.Late)
				fmt.Fprintf(w, "Missing:        %t\n", sub.Missing)
				return nil
			})
		},
	}
	cmd.Flags().String("course", "", "course ID (required)")
	cmd.Flags().String("assignment", "", "assignment ID (required)")
	cmd.Flags().String("user", "", "user ID or 'self' (required)")
	cmd.Flags().Bool("json", false, "output JSON envelope")
	return cmd
}

func newSubmissionsDownloadCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "download",
		Short: "Download submission files for an assignment",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := getClientFromContext(cmd.Context())
			if err != nil {
				return err
			}
			cfg := GetConfig(cmd.Context())
			jsonMode := isJSONMode(cmd)

			courseID, _ := cmd.Flags().GetString("course")
			assignmentID, _ := cmd.Flags().GetString("assignment")
			outDir, _ := cmd.Flags().GetString("out")
			noOverwrite, _ := cmd.Flags().GetBool("no-overwrite")
			if courseID == "" {
				return fmt.Errorf("--course is required")
			}
			if assignmentID == "" {
				return fmt.Errorf("--assignment is required")
			}
			if outDir == "" {
				return fmt.Errorf("--out is required")
			}

			result, err := DownloadSubmissions(cmd.Context(), client, courseID, assignmentID, outDir, DownloadOptions{
				NoOverwrite: noOverwrite,
			})

			if jsonMode {
				if pfErr, ok := err.(*PartialFailureError); ok {
					meta := canvas.Meta{Profile: cfg.Profile, BaseURL: cfg.BaseURL, Warnings: []string{pfErr.Error()}}
					env := output.NewSuccess(result, "submissions.download", meta)
					return writeEnvelope(cmd.OutOrStdout(), cfg, &env)
				}
				if err != nil {
					return writeError(cmd.OutOrStdout(), cfg, err, "submissions.download", jsonMode)
				}
				return writeOutput(cmd.OutOrStdout(), cfg, result, "submissions.download", jsonMode)
			}

			if result != nil {
				w := cmd.OutOrStdout()
				fmt.Fprintf(w, "Downloaded %d/%d files\n", result.Downloaded, result.Total)
				if result.Failed > 0 {
					fmt.Fprintf(w, "%d failures (see manifest for details)\n", result.Failed)
				}
				if result.ManifestPath != "" {
					fmt.Fprintf(w, "Manifest: %s\n", result.ManifestPath)
				}
			}
			return err
		},
	}
	cmd.Flags().String("course", "", "course ID (required)")
	cmd.Flags().String("assignment", "", "assignment ID (required)")
	cmd.Flags().String("out", "", "output directory (required)")
	cmd.Flags().Bool("no-overwrite", false, "skip files that already exist")
	cmd.Flags().Bool("json", false, "output JSON envelope")
	return cmd
}

func newSubmissionsCommentCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "comment",
		Short: "Add a comment to a submission",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd.Context())
			if cfg == nil {
				return fmt.Errorf("no config loaded")
			}

			courseID, _ := cmd.Flags().GetString("course")
			assignmentID, _ := cmd.Flags().GetString("assignment")
			userID, _ := cmd.Flags().GetString("user")
			comment, _ := cmd.Flags().GetString("comment")
			dryRun, _ := cmd.Flags().GetBool("dry-run")
			confirm, _ := cmd.Flags().GetBool("confirm")
			jsonMode, _ := cmd.Flags().GetBool("json")

			if courseID == "" {
				return fmt.Errorf("--course is required")
			}
			if assignmentID == "" {
				return fmt.Errorf("--assignment is required")
			}
			if userID == "" {
				return fmt.Errorf("--user is required")
			}
			if comment == "" {
				return fmt.Errorf("--comment is required")
			}

			path := fmt.Sprintf("/api/v1/courses/%s/assignments/%s/submissions/%s", courseID, assignmentID, userID)
			payload := fmt.Sprintf(`{"comment":{"text_comment":%q}}`, comment)

			spec := MutationSpec{
				Command:        "submissions.comment",
				Level:          safety.HighRiskWrite,
				Method:         "PUT",
				Path:           path,
				DryRun:         dryRun,
				Confirm:        confirm,
				ResourceIDs:    []string{courseID, assignmentID, userID},
				PayloadSummary: payload,
				AuditBody:      payload,
			}

			return Run(cmd.Context(), cfg, cmd.OutOrStdout(), jsonMode, &spec,
				func(ctx context.Context, client *canvas.Client) (any, int, error) {
					sub, err := canvas.AddComment(ctx, client, courseID, assignmentID, userID, comment)
					if err != nil {
						return nil, 0, err
					}
					return sub, 200, nil
				},
				func(w io.Writer, _ any) error {
					fmt.Fprintf(w, "Comment added for user %s on assignment %s\n", userID, assignmentID)
					return nil
				},
			)
		},
	}
	cmd.Flags().String("course", "", "course ID (required)")
	cmd.Flags().String("assignment", "", "assignment ID (required)")
	cmd.Flags().String("user", "", "user ID (required)")
	cmd.Flags().String("comment", "", "comment text (required)")
	cmd.Flags().Bool("dry-run", false, "preview without sending")
	cmd.Flags().Bool("confirm", false, "confirm write operation")
	cmd.Flags().Bool("json", false, "output JSON envelope")
	return cmd
}

type submissionDownloadJob struct {
	index     int
	att       *canvas.Attachment
	localDir  string
	localPath string
	waitFor   <-chan struct{}
}

func DownloadSubmissions(ctx context.Context, client *canvas.Client, courseID, assignmentID, outDir string, opts DownloadOptions) (*DownloadResult, error) {
	submissions, _, err := canvas.ListSubmissions(ctx, client, courseID, assignmentID, &canvas.RequestOptions{})
	if err != nil {
		return nil, fmt.Errorf("list submissions: %w", err)
	}

	total := 0
	for i := range submissions {
		total += len(submissions[i].Attachments)
	}
	entries := make([]ManifestEntry, total)
	jobs := make([]submissionDownloadJob, 0, total)
	jobIndex := 0
	for i := range submissions {
		sub := &submissions[i]
		sortableName := "unknown"
		userName := ""
		if sub.User != nil {
			if sub.User.SortableName != "" {
				sortableName = sub.User.SortableName
			}
			userName = sub.User.Name
		}

		for j := range sub.Attachments {
			att := &sub.Attachments[j]
			localDir := filepath.Join(outDir, assignmentID, sortableName+"_"+sub.UserID)
			localPath := filepath.Join(localDir, sub.ID+"_"+att.Filename)
			entries[jobIndex] = ManifestEntry{
				SubmissionID: sub.ID,
				UserID:       sub.UserID,
				UserName:     userName,
				SortableName: sortableName,
				AttachmentID: att.ID,
				Filename:     att.Filename,
				OriginalURL:  att.URL,
				LocalPath:    localPath,
				Size:         att.Size,
			}
			jobs = append(jobs, submissionDownloadJob{
				index:     jobIndex,
				att:       att,
				localDir:  localDir,
				localPath: localPath,
			})
			jobIndex++
		}
	}

	concurrency := opts.Concurrency
	if concurrency == 0 {
		concurrency = 4
	}
	if concurrency < 1 {
		concurrency = 1
	}
	if concurrency > 8 {
		concurrency = 8
	}

	done := make([]chan struct{}, len(jobs))
	for i := range done {
		done[i] = make(chan struct{})
	}
	lastJobByPath := make(map[string]int, len(jobs))
	for i := range jobs {
		if previous, ok := lastJobByPath[jobs[i].localPath]; ok {
			jobs[i].waitFor = done[previous]
		}
		lastJobByPath[jobs[i].localPath] = i
	}

	jobErrors := make([]error, len(jobs))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for i := range jobs {
		job := jobs[i]
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if job.waitFor != nil {
				<-job.waitFor
			}
			defer close(done[job.index])

			entry := &entries[job.index]
			if opts.NoOverwrite {
				if _, statErr := os.Stat(job.localPath); statErr == nil {
					entry.DownloadStatus = "skipped"
					return
				}
			}

			if mkErr := os.MkdirAll(job.localDir, 0o755); mkErr != nil {
				entry.DownloadStatus = "error"
				entry.Error = mkErr.Error()
				jobErrors[job.index] = mkErr
				return
			}

			if dlErr := downloadAttachment(ctx, client, job.att, job.localPath); dlErr != nil {
				entry.DownloadStatus = "error"
				entry.Error = dlErr.Error()
				jobErrors[job.index] = dlErr
				return
			}
			entry.DownloadStatus = "ok"
		}()
	}
	wg.Wait()

	result := &DownloadResult{Total: len(entries)}
	failures := make([]error, 0)
	for i := range entries {
		switch entries[i].DownloadStatus {
		case "ok", "skipped":
			result.Downloaded++
		case "error":
			result.Failed++
			failures = append(failures, jobErrors[i])
		}
	}

	assignDir := filepath.Join(outDir, assignmentID)
	if mkErr := os.MkdirAll(assignDir, 0o755); mkErr != nil {
		return result, fmt.Errorf("create assignment directory: %w", mkErr)
	}
	manifestPath, manifestErr := writeSubmissionManifests(assignDir, entries)
	if manifestErr != nil {
		return result, manifestErr
	}
	result.ManifestPath = manifestPath

	if result.Failed > 0 {
		return result, &PartialFailureError{Result: result, Errors: failures}
	}
	return result, nil
}

func writeSubmissionManifests(assignDir string, entries []ManifestEntry) (string, error) {
	manifestJSONPath := filepath.Join(assignDir, "manifest.json")
	jsonData, jsonErr := json.MarshalIndent(entries, "", "  ")
	if jsonErr != nil {
		return "", fmt.Errorf("marshal manifest: %w", jsonErr)
	}
	if writeErr := os.WriteFile(manifestJSONPath, jsonData, 0o644); writeErr != nil {
		return "", fmt.Errorf("write manifest.json: %w", writeErr)
	}

	manifestNDJSONPath := filepath.Join(assignDir, "manifest.ndjson")
	ndjsonFile, ndErr := os.Create(manifestNDJSONPath)
	if ndErr != nil {
		return "", fmt.Errorf("create manifest.ndjson: %w", ndErr)
	}
	writer := bufio.NewWriter(ndjsonFile)
	enc := json.NewEncoder(writer)
	for i := range entries {
		if encErr := enc.Encode(&entries[i]); encErr != nil {
			_ = ndjsonFile.Close()
			return "", fmt.Errorf("encode manifest.ndjson entry: %w", encErr)
		}
	}
	if flushErr := writer.Flush(); flushErr != nil {
		_ = ndjsonFile.Close()
		return "", fmt.Errorf("flush manifest.ndjson: %w", flushErr)
	}
	if closeErr := ndjsonFile.Close(); closeErr != nil {
		return "", fmt.Errorf("close manifest.ndjson: %w", closeErr)
	}
	return manifestJSONPath, nil
}

func downloadAttachment(ctx context.Context, client *canvas.Client, att *canvas.Attachment, localPath string) error {
	targetDir := filepath.Dir(localPath)
	stagingDir, err := os.MkdirTemp(targetDir, ".canvas-download-")
	if err != nil {
		return fmt.Errorf("create staging directory: %w", err)
	}
	defer func() {
		_ = os.Remove(stagingDir)
	}()

	tempPath := filepath.Join(stagingDir, "attachment")
	f, err := os.OpenFile(tempPath, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return fmt.Errorf("create file: %w", err)
	}
	completed := false
	defer func() {
		if !completed {
			_ = f.Close()
			_ = os.Remove(tempPath)
		}
	}()
	if info, statErr := os.Stat(localPath); statErr == nil {
		if err := f.Chmod(info.Mode().Perm()); err != nil {
			return fmt.Errorf("set file permissions: %w", err)
		}
	}

	if err := canvas.DownloadURL(ctx, client, att.URL, f); err != nil {
		return fmt.Errorf("download attachment %s: %w", att.ID, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close file: %w", err)
	}
	if err := os.Rename(tempPath, localPath); err != nil {
		return fmt.Errorf("move downloaded file: %w", err)
	}
	completed = true
	return nil
}
