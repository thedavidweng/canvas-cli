package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/thedavidweng/canvas-cli/internal/canvas"
	"github.com/thedavidweng/canvas-cli/internal/safety"
)

// NewFilesCmd returns the `files` parent command.
func NewFilesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "files",
		Short: "Manage files",
		Long:  `List, download, and upload Canvas files.`,
	}

	cmd.AddCommand(newFilesListCmd())
	cmd.AddCommand(newFilesGetCmd())
	cmd.AddCommand(newFilesDownloadCmd())
	cmd.AddCommand(newFilesDownloadCourseCmd())
	cmd.AddCommand(newFilesUploadCmd())

	return cmd
}

func newFilesListCmd() *cobra.Command {
	return newListCommand(listCommandSpec[canvas.File]{
		use: "list", short: "List files in a course", name: "files.list",
		flags: []cliFlagSpec{stringFlag("course", "course ID (required)", "")}, required: []string{"course"},
		fetch: paginatedCourseList(canvas.ListFiles),
		columns: []listColumnSpec[canvas.File]{
			column(func(f canvas.File) string { return f.ID }), column(func(f canvas.File) string { return f.DisplayName }),
			column(func(f canvas.File) string { return fmt.Sprintf("%d", f.Size) }), column(func(f canvas.File) string { return f.ContentType }),
		},
	})
}

func newFilesGetCmd() *cobra.Command {
	return newGetCommand(getCommandSpec[canvas.File]{
		use: "get FILE_ID", short: "Get a file by ID", name: "files.get", args: cobra.ExactArgs(1),
		fetch: argGet(canvas.GetFile),
		render: func(w io.Writer, file canvas.File) error {
			fmt.Fprintf(w, "ID:           %s\nDisplay Name: %s\nFilename:     %s\nContent Type: %s\nSize:         %d\nCreated At:   %s\nUpdated At:   %s\n", file.ID, file.DisplayName, file.Filename, file.ContentType, file.Size, file.CreatedAt, file.UpdatedAt)
			return nil
		},
	})
}

func newFilesDownloadCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "download FILE_ID",
		Short: "Download a file to a local path",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd.Context())
			if cfg == nil {
				return fmt.Errorf("no config loaded")
			}

			fileID := args[0]
			outPath, _ := cmd.Flags().GetString("out")
			noOverwrite, _ := cmd.Flags().GetBool("no-overwrite")

			if outPath == "" {
				return fmt.Errorf("--out is required")
			}

			if noOverwrite {
				if _, err := os.Stat(outPath); err == nil {
					return fmt.Errorf("file already exists: %s", outPath)
				}
			}

			client := newClientFromCfg(cfg)

			f, err := os.Create(outPath)
			if err != nil {
				return fmt.Errorf("create output file: %w", err)
			}
			defer f.Close()

			if err := canvas.DownloadFile(cmd.Context(), client, fileID, f); err != nil {
				return err
			}

			w := cmd.OutOrStdout()
			fmt.Fprintf(w, "Downloaded file %s to %s\n", fileID, outPath)
			return nil
		},
	}
	cmd.Flags().String("out", "", "output file path (required)")
	cmd.Flags().Bool("no-overwrite", false, "fail if output file already exists")
	return cmd
}

func newFilesDownloadCourseCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "download-course",
		Short: "Download all files for a course",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := getClientFromContext(cmd.Context())
			if err != nil {
				return err
			}
			cfg := GetConfig(cmd.Context())

			courseID, _ := cmd.Flags().GetString("course")
			if courseID == "" {
				return fmt.Errorf("--course is required")
			}
			outDir, _ := cmd.Flags().GetString("out")
			if outDir == "" {
				return fmt.Errorf("--out is required")
			}
			noOverwrite, _ := cmd.Flags().GetBool("no-overwrite")
			jsonMode, _ := cmd.Flags().GetBool("json")

			result, err := canvas.DownloadCourseFiles(cmd.Context(), client, canvas.DownloadCourseFilesOptions{
				CourseID:    courseID,
				OutDir:      outDir,
				NoOverwrite: noOverwrite,
			})
			if err != nil {
				return writeError(cmd.OutOrStdout(), cfg, err, "files.download-course", jsonMode)
			}

			return writeOutput(cmd.OutOrStdout(), cfg, result, "files.download-course", jsonMode, func(w io.Writer) error {
				fmt.Fprintf(w, "Downloaded %d/%d files\n", result.Downloaded, result.Total)
				if result.Failed > 0 {
					fmt.Fprintf(w, "%d failures (see manifest for details)\n", result.Failed)
				}
				if result.ManifestPath != "" {
					fmt.Fprintf(w, "Manifest: %s\n", result.ManifestPath)
				}
				return nil
			})
		},
	}
	cmd.Flags().String("course", "", "course ID (required)")
	cmd.Flags().String("out", "", "output directory (required)")
	cmd.Flags().Bool("no-overwrite", false, "skip files that already exist")
	cmd.Flags().Bool("json", false, "output JSON envelope")
	return cmd
}

func newFilesUploadCmd() *cobra.Command {
	return newMutationCommand(&mutationCommandSpec{
		use: "upload", short: "Upload a file to a course", json: true, dryRunUsage: "preview mutation without sending", confirmUsage: "confirm write operation",
		flags: []cliFlagSpec{
			stringFlag("course", "course ID (required)", ""), stringFlag("file", "file path to upload (required)", ""), stringFlag("folder", "target folder path (optional)", ""),
		},
		required: []string{"course", "file"},
		prepare: func(cmd *cobra.Command, _ []string) (*MutationSpec, any, error) {
			courseID, _ := cmd.Flags().GetString("course")
			filePath, _ := cmd.Flags().GetString("file")
			folder, _ := cmd.Flags().GetString("folder")
			return &MutationSpec{
				Command: "files.upload", Level: safety.LowRiskWrite, Method: "POST",
				Path: fmt.Sprintf("/api/v1/courses/%s/files", courseID), ResourceIDs: []string{courseID},
				PayloadSummary: fmt.Sprintf("file=%s folder=%s", filePath, folder),
				AuditBody:      fmt.Sprintf(`{"file":%q,"folder":%q}`, filepath.Base(filePath), folder),
			}, nil, nil
		},
		do: func(ctx context.Context, client *canvas.Client, cmd *cobra.Command, _ []string, _ any) (any, int, error) {
			courseID, _ := cmd.Flags().GetString("course")
			filePath, _ := cmd.Flags().GetString("file")
			content, err := os.ReadFile(filePath)
			if err != nil {
				return nil, 0, &mutationInputError{err: fmt.Errorf("read file %s: %w", filePath, err)}
			}
			fileID, err := canvas.UploadFile(ctx, client, courseID, filePath, content)
			if err != nil {
				return nil, 0, fmt.Errorf("upload file: %w", err)
			}
			return map[string]string{"id": fileID, "name": filepath.Base(filePath)}, 200, nil
		},
		human: func(w io.Writer, data any, _ *cobra.Command, _ []string) error {
			result, _ := data.(map[string]string)
			fmt.Fprintf(w, "Uploaded file %s (ID: %s)\n", result["name"], result["id"])
			return nil
		},
	})
}
