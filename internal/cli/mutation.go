package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/thedavidweng/canvas-cli/internal/canvas"
	"github.com/thedavidweng/canvas-cli/internal/config"
	"github.com/thedavidweng/canvas-cli/internal/output"
	"github.com/thedavidweng/canvas-cli/internal/safety"
)

// MutationSpec describes a write operation for the centralized safety,
// dry-run, audit, and error-normalization pipeline.
type MutationSpec struct {
	Command        string
	Level          safety.SafetyLevel
	Method         string
	Path           string
	DryRun         bool
	Confirm        bool
	ResourceIDs    []string
	PayloadSummary string
	AuditBody      string
	Resource       map[string]string
}

// Doer performs the Canvas API call inside Run, returning the result data (for
// JSON output), the HTTP response status (for audit), and any error.
type Doer func(ctx context.Context, client *canvas.Client) (data any, responseStatus int, err error)

// CheckAndPreview evaluates the safety policy and, on dry-run, prints the
// preview to w and returns true so the handler short-circuits. Returns an
// *exitError when the safety policy blocks the operation.
func CheckAndPreview(cfg *config.ResolvedConfig, w io.Writer, spec *MutationSpec) (bool, error) {
	if err := checkSafetyLevel(cfg, spec.DryRun, spec.Confirm, spec.Level); err != nil {
		return false, err
	}
	if spec.DryRun {
		preview := safety.FormatPreview(safety.Preview{
			Method:         spec.Method,
			Path:           spec.Path,
			ResourceIDs:    spec.ResourceIDs,
			PayloadSummary: spec.PayloadSummary,
		})
		fmt.Fprintln(w, preview)
		return true, nil
	}
	return false, nil
}

// RecordAudit writes an audit event for a mutation outcome.
func RecordAudit(cfg *config.ResolvedConfig, spec *MutationSpec, responseStatus int, success bool) {
	writeAuditWithResource(cfg, spec.Command, spec.Method, spec.Path, spec.AuditBody, false, responseStatus, success, spec.Resource)
}

type mutationInputError struct {
	err error
}

func (e *mutationInputError) Error() string { return e.err.Error() }
func (e *mutationInputError) Unwrap() error { return e.err }

type emittedMutationError struct {
	msg      string
	exitCode int
}

func (e *emittedMutationError) Error() string { return e.msg }
func (e *emittedMutationError) ExitCode() int { return e.exitCode }

// Run executes a mutation through the full pipeline: safety check, dry-run
// preview, canvas call, audit logging, and output. In JSON mode it writes the
// success/error envelope; otherwise humanFn (if non-nil) renders the result.
func Run(ctx context.Context, cfg *config.ResolvedConfig, w io.Writer, jsonMode bool, spec *MutationSpec, do Doer, humanFn func(w io.Writer, data any) error) error {
	dryRun, err := CheckAndPreview(cfg, w, spec)
	if err != nil {
		return err
	}
	if dryRun {
		return nil
	}

	client := newClientFromCfg(cfg)
	data, responseStatus, err := do(ctx, client)
	if err != nil {
		RecordAudit(cfg, spec, responseStatus, false)
		if writeErr := writeError(w, cfg, err, spec.Command, jsonMode); writeErr != nil {
			return writeErr
		}
		var inputErr *mutationInputError
		if errors.As(err, &inputErr) {
			return &emittedMutationError{msg: err.Error(), exitCode: output.CodeGenericError}
		}
		return nil
	}

	RecordAudit(cfg, spec, responseStatus, true)

	if jsonMode {
		env := output.NewSuccess(data, spec.Command, canvas.Meta{
			Profile: cfg.Profile,
			BaseURL: cfg.BaseURL,
		})
		return writeEnvelope(w, cfg, &env)
	}

	if humanFn != nil {
		return humanFn(w, data)
	}
	return nil
}

type mutationCommandSpec struct {
	use          string
	short        string
	args         cobra.PositionalArgs
	flags        []cliFlagSpec
	required     []string
	json         bool
	dryRunUsage  string
	confirmUsage string
	prepare      func(*cobra.Command, []string) (*MutationSpec, any, error)
	do           func(context.Context, *canvas.Client, *cobra.Command, []string, any) (any, int, error)
	human        func(io.Writer, any, *cobra.Command, []string) error
}

func newMutationCommand(spec *mutationCommandSpec) *cobra.Command {
	cmd := &cobra.Command{
		Use:   spec.use,
		Short: spec.short,
		Args:  spec.args,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd.Context())
			if cfg == nil {
				return fmt.Errorf("no config loaded")
			}
			for _, name := range spec.required {
				v, _ := cmd.Flags().GetString(name)
				if v == "" {
					return fmt.Errorf("--%s is required", name)
				}
			}

			mut, state, err := spec.prepare(cmd, args)
			if err != nil {
				return err
			}
			mut.DryRun, _ = cmd.Flags().GetBool("dry-run")
			mut.Confirm, _ = cmd.Flags().GetBool("confirm")
			jsonMode := false
			if spec.json {
				jsonMode, _ = cmd.Flags().GetBool("json")
			}

			return Run(cmd.Context(), cfg, cmd.OutOrStdout(), jsonMode, mut,
				func(ctx context.Context, client *canvas.Client) (any, int, error) {
					return spec.do(ctx, client, cmd, args, state)
				},
				func(w io.Writer, data any) error {
					return spec.human(w, data, cmd, args)
				},
			)
		},
	}
	for _, flag := range spec.flags {
		if flag.kind == boolCLIFlag {
			cmd.Flags().Bool(flag.name, false, flag.usage)
		} else {
			cmd.Flags().String(flag.name, "", flag.usage)
		}
	}
	cmd.Flags().Bool("dry-run", false, spec.dryRunUsage)
	cmd.Flags().Bool("confirm", false, spec.confirmUsage)
	if spec.json {
		cmd.Flags().Bool("json", false, "output JSON envelope")
	}
	return cmd
}
