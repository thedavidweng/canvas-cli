package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/thedavidweng/canvas-cli/internal/canvas"
	"github.com/thedavidweng/canvas-cli/internal/config"
	"github.com/thedavidweng/canvas-cli/internal/output"
)

// newCoursesExportCmd returns `courses export`.
func newCoursesExportCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "export",
		Short: "Export course content",
		Long: `Export course content in various formats.

Supported formats:
  epub             - ePub format (for e-readers)
  common_cartridge - Common Cartridge (.imscc) format
  qti              - QTI format (quizzes only)
  zip              - Zip archive of files

The export is asynchronous — the CLI polls until complete, then downloads
the file to the current directory (or --out path).`,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := getClientFromContext(cmd.Context())
			if err != nil {
				return err
			}
			cfg := GetConfig(cmd.Context())

			jsonMode, _ := cmd.Flags().GetBool("json")
			courseID, _ := cmd.Flags().GetString("course")
			format, _ := cmd.Flags().GetString("format")
			outPath, _ := cmd.Flags().GetString("out")
			noWait, _ := cmd.Flags().GetBool("no-wait")

			if courseID == "" {
				return fmt.Errorf("--course is required")
			}
			if format == "" {
				return fmt.Errorf("--format is required (epub, common_cartridge, qti, zip)")
			}

			w := cmd.OutOrStdout()

			if format == "epub" {
				return exportEpub(cmd.Context(), client, w, courseID, outPath, noWait, jsonMode, cfg)
			}
			return exportContent(cmd.Context(), client, w, courseID, format, outPath, noWait, jsonMode, cfg)
		},
	}

	cmd.Flags().String("course", "", "course ID (required)")
	cmd.Flags().String("format", "", "export format: epub, common_cartridge, qti, zip")
	cmd.Flags().String("out", "", "output file path (default: auto-generated)")
	cmd.Flags().Bool("no-wait", false, "start export but don't wait for completion")
	cmd.Flags().Bool("json", false, "output JSON envelope")

	return cmd
}

// newCoursesExportsCmd returns `courses exports`.
func newCoursesExportsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "exports",
		Short: "List past content exports",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := getClientFromContext(cmd.Context())
			if err != nil {
				return err
			}
			cfg := GetConfig(cmd.Context())

			jsonMode, _ := cmd.Flags().GetBool("json")
			courseID, _ := cmd.Flags().GetString("course")

			if courseID == "" {
				return fmt.Errorf("--course is required")
			}

			exports, _, err := canvas.ListContentExports(cmd.Context(), client, courseID)
			if err != nil {
				return writeError(cmd.OutOrStdout(), cfg, err, "courses.exports", jsonMode)
			}

			return writeOutput(cmd.OutOrStdout(), cfg, exports, "courses.exports", jsonMode, func(w io.Writer) error {
				tbl := output.Table{
					Headers: []string{"ID", "Type", "State", "Created"},
				}
				for _, e := range exports {
					tbl.Rows = append(tbl.Rows, []string{e.ID, e.ExportType, e.WorkflowState, e.CreatedAt})
				}
				return tbl.Render(w, cfg.OutputNoColor)
			})
		},
	}

	cmd.Flags().String("course", "", "course ID (required)")
	cmd.Flags().Bool("json", false, "output JSON envelope")

	return cmd
}

type courseExportState struct {
	data        any
	id          string
	progressURL string
	exportType  string
	attachment  *canvas.Attachment
}

type courseExportFlow struct {
	label        string
	extension    string
	start        func(context.Context, *canvas.Client, string) (courseExportState, error)
	fetch        func(context.Context, *canvas.Client, string, string) (courseExportState, error)
	renderNoWait func(io.Writer, courseExportState)
}

func runCourseExport(ctx context.Context, client *canvas.Client, w io.Writer, courseID, outPath string, noWait, jsonMode bool, cfg *config.ResolvedConfig, flow courseExportFlow) error {
	fmt.Fprintf(w, "Starting %s export for course %s...\n", flow.label, courseID)

	export, err := flow.start(ctx, client, courseID)
	if err != nil {
		return err
	}

	if noWait {
		return writeOutput(w, cfg, export.data, "courses.export", jsonMode, func(w io.Writer) error {
			flow.renderNoWait(w, export)
			return nil
		})
	}

	fmt.Fprintf(w, "Waiting for export to complete")
	if err := waitForComplete(ctx, client, export.progressURL, w); err != nil {
		return err
	}

	export, err = flow.fetch(ctx, client, courseID, export.id)
	if err != nil {
		return err
	}

	if export.attachment == nil || export.attachment.URL == "" {
		return fmt.Errorf("export completed but no download URL available")
	}

	if outPath == "" {
		outPath = fmt.Sprintf("course-%s%s", courseID, flow.extension)
	}

	fmt.Fprintf(w, "\nDownloading to %s...\n", outPath)
	if err := downloadToFile(ctx, client, export.attachment.URL, outPath); err != nil {
		return err
	}

	fmt.Fprintf(w, "Done! Saved to %s\n", outPath)
	return nil
}

func exportEpub(ctx context.Context, client *canvas.Client, w io.Writer, courseID, outPath string, noWait, jsonMode bool, cfg *config.ResolvedConfig) error {
	return runCourseExport(ctx, client, w, courseID, outPath, noWait, jsonMode, cfg, courseExportFlow{
		label:     "ePub",
		extension: ".epub",
		start: func(ctx context.Context, client *canvas.Client, courseID string) (courseExportState, error) {
			export, err := canvas.StartEpubExport(ctx, client, courseID)
			return courseExportState{data: export, id: export.ID, progressURL: export.ProgressURL, attachment: export.Attachment}, err
		},
		fetch: func(ctx context.Context, client *canvas.Client, courseID, exportID string) (courseExportState, error) {
			export, err := canvas.GetEpubExport(ctx, client, courseID, exportID)
			return courseExportState{data: export, id: export.ID, progressURL: export.ProgressURL, attachment: export.Attachment}, err
		},
		renderNoWait: func(w io.Writer, export courseExportState) {
			fmt.Fprintf(w, "Export started (ID: %s)\n", export.id)
			fmt.Fprintf(w, "Poll progress at: %s\n", export.progressURL)
		},
	})
}

func exportContent(ctx context.Context, client *canvas.Client, w io.Writer, courseID, format, outPath string, noWait, jsonMode bool, cfg *config.ResolvedConfig) error {
	ext := ".zip"
	if format == "common_cartridge" {
		ext = ".imscc"
	}
	return runCourseExport(ctx, client, w, courseID, outPath, noWait, jsonMode, cfg, courseExportFlow{
		label:     format,
		extension: ext,
		start: func(ctx context.Context, client *canvas.Client, courseID string) (courseExportState, error) {
			export, err := canvas.StartContentExport(ctx, client, courseID, format)
			return courseExportState{data: export, id: export.ID, progressURL: export.ProgressURL, exportType: export.ExportType, attachment: export.Attachment}, err
		},
		fetch: func(ctx context.Context, client *canvas.Client, courseID, exportID string) (courseExportState, error) {
			export, err := canvas.GetContentExport(ctx, client, courseID, exportID)
			return courseExportState{data: export, id: export.ID, progressURL: export.ProgressURL, exportType: export.ExportType, attachment: export.Attachment}, err
		},
		renderNoWait: func(w io.Writer, export courseExportState) {
			fmt.Fprintf(w, "Export started (ID: %s, type: %s)\n", export.id, export.exportType)
			fmt.Fprintf(w, "Poll progress at: %s\n", export.progressURL)
		},
	})
}

func waitForComplete(ctx context.Context, client *canvas.Client, progressURL string, w io.Writer) error {
	for {
		progress, err := canvas.GetProgress(ctx, client, progressURL)
		if err != nil {
			return fmt.Errorf("check progress: %w", err)
		}

		switch progress.WorkflowState {
		case "completed":
			fmt.Fprintf(w, ". done!\n")
			return nil
		case "failed":
			fmt.Fprintf(w, "\n")
			return fmt.Errorf("export failed")
		}

		fmt.Fprintf(w, ".")
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func downloadToFile(ctx context.Context, client *canvas.Client, url, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create file: %w", err)
	}
	defer f.Close()

	return canvas.DownloadExport(ctx, client, url, f)
}
