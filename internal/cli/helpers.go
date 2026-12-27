package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"github.com/thedavidweng/canvas-cli/internal/audit"
	"github.com/thedavidweng/canvas-cli/internal/canvas"
	"github.com/thedavidweng/canvas-cli/internal/config"
	"github.com/thedavidweng/canvas-cli/internal/output"
	"github.com/thedavidweng/canvas-cli/internal/safety"
)

func getClientFromContext(ctx context.Context) (*canvas.Client, error) {
	cfg := GetConfig(ctx)
	if cfg == nil {
		return nil, fmt.Errorf("no config loaded")
	}
	return newClientFromCfg(cfg), nil
}

func newClientFromCfg(cfg *config.ResolvedConfig) *canvas.Client {
	client := canvas.NewClient(cfg.BaseURL, cfg.Token, "dev", cfg.TimeoutDuration, cfg.Retries)
	if cfg.Token == "" && cfg.Cookie != "" {
		client.WithCookie(cfg.Cookie, cfg.CSRFToken)
	}
	if cfg.OAuthTransport != nil {
		client.SetHTTPClient(&http.Client{
			Timeout:       cfg.TimeoutDuration,
			Transport:     cfg.OAuthTransport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		})
	}
	return client
}

// cookieAuthBaseURL returns cfg.BaseURL as a variadic slice when cookie auth is
// active (token absent, cookie present), enabling session-expiry detection in
// NormalizeError. Returns nil otherwise.
func cookieAuthBaseURL(cfg *config.ResolvedConfig) []string {
	if cfg.Token == "" && cfg.Cookie != "" {
		return []string{cfg.BaseURL}
	}
	return nil
}

func isJSONMode(cmd *cobra.Command) bool {
	v, _ := cmd.Flags().GetBool("json")
	return v
}

// writeEnvelope stamps request-scoped meta (duration_ms) and serializes the
// envelope, honoring --pretty from cfg. It is the single JSON emit chokepoint.
func writeEnvelope(w io.Writer, cfg *config.ResolvedConfig, env *canvas.Envelope) error {
	if env.Meta.RequestID == "" {
		env.Meta.RequestID = uuid.NewString()
	}
	if env.Meta.DurationMS == 0 && !cfg.StartTime.IsZero() {
		env.Meta.DurationMS = time.Since(cfg.StartTime).Milliseconds()
	}
	return output.WriteJSON(w, env, cfg.OutputJSONPretty)
}

// writeOutput writes data as a JSON envelope when jsonMode is true, or calls
// humanFn otherwise. With no humanFn and jsonMode false, nothing is written.
func writeOutput(w io.Writer, cfg *config.ResolvedConfig, data any, command string, jsonMode bool, humanFn ...func(io.Writer) error) error {
	if jsonMode {
		env := output.NewSuccess(data, command, canvas.Meta{
			Profile: cfg.Profile,
			BaseURL: cfg.BaseURL,
		})
		return writeEnvelope(w, cfg, &env)
	}
	if len(humanFn) > 0 && humanFn[0] != nil {
		return humanFn[0](w)
	}
	return nil
}

func writeError(w io.Writer, cfg *config.ResolvedConfig, err error, command string, jsonMode bool) error {
	return writeErrorWithCode(w, cfg, err, command, "CANVAS_API_ERROR", "api", jsonMode)
}

func writeNetworkError(w io.Writer, cfg *config.ResolvedConfig, err error, command string, jsonMode bool) error {
	return writeErrorWithCode(w, cfg, err, command, "CANVAS_NETWORK_ERROR", "network", jsonMode)
}

// writeErrorWithCode writes an error envelope when jsonMode is true; otherwise
// it returns an *exitError carrying the process exit code mapped from category.
func writeErrorWithCode(w io.Writer, cfg *config.ResolvedConfig, err error, command, code, category string, jsonMode bool) error {
	if jsonMode {
		env := output.NewError(&canvas.ErrorInfo{
			Code:     code,
			Message:  err.Error(),
			Category: category,
		}, command)
		return writeEnvelope(w, cfg, &env)
	}
	return &exitError{msg: err.Error(), exitCode: output.ExitCodeForCategory(category)}
}

// exitError is an error that carries a process exit code.
type exitError struct {
	msg      string
	exitCode int
}

func (e *exitError) Error() string { return e.msg }
func (e *exitError) ExitCode() int { return e.exitCode }

// checkSafetyLevel evaluates the safety policy at the given level, returning an
// *exitError carrying the safety exit code when the operation is blocked.
func checkSafetyLevel(cfg *config.ResolvedConfig, dryRun, confirm bool, level safety.SafetyLevel) error {
	policy := safety.NewPolicy(cfg.ReadOnly, dryRun, confirm)
	if err := policy.Check(level); err != nil {
		if se, ok := errors.AsType[*safety.SafetyError](err); ok {
			return &exitError{msg: se.Message, exitCode: se.ExitCode}
		}
		return err
	}
	return nil
}

func writeAudit(cfg *config.ResolvedConfig, command, method, path, body string, dryRun bool, responseStatus int, success bool) {
	writeAuditWithResource(cfg, command, method, path, body, dryRun, responseStatus, success, nil)
}

func writeAuditWithResource(cfg *config.ResolvedConfig, command, method, path, body string, dryRun bool, responseStatus int, success bool, resource map[string]string) {
	if !cfg.AuditEnabled {
		return
	}
	if resource == nil {
		resource = map[string]string{}
	}
	auditor := audit.NewAuditor(cfg.AuditPath, cfg.AuditEnabled)
	_ = auditor.WriteEvent(&canvas.AuditEvent{
		Time:           time.Now().UTC().Format(time.RFC3339),
		SchemaVersion:  output.SchemaVersion,
		Command:        command,
		Profile:        cfg.Profile,
		BaseURL:        cfg.BaseURL,
		Method:         method,
		Path:           path,
		Resource:       resource,
		RequestHash:    audit.HashBody(body),
		ResponseStatus: responseStatus,
		DryRun:         dryRun,
		Success:        success,
	})
}

type cliFlagKind int

const (
	stringCLIFlag cliFlagKind = iota
	boolCLIFlag
)

type cliFlagSpec struct {
	name       string
	usage      string
	kind       cliFlagKind
	queryKey   string
	queryValue string
	csv        bool
}

func stringFlag(name, usage, queryKey string) cliFlagSpec {
	return cliFlagSpec{name: name, usage: usage, kind: stringCLIFlag, queryKey: queryKey}
}

func csvFlag(name, usage, queryKey string) cliFlagSpec {
	return cliFlagSpec{name: name, usage: usage, kind: stringCLIFlag, queryKey: queryKey, csv: true}
}

func boolQueryFlag(name, usage, queryKey, queryValue string) cliFlagSpec {
	return cliFlagSpec{name: name, usage: usage, kind: boolCLIFlag, queryKey: queryKey, queryValue: queryValue}
}

type listColumnSpec[T any] struct {
	value func(T) string
}

func column[T any](value func(T) string) listColumnSpec[T] {
	return listColumnSpec[T]{value: value}
}

func paginatedList[T any](fn func(context.Context, *canvas.Client, url.Values) ([]T, canvas.PaginationMeta, error)) func(context.Context, *canvas.Client, *cobra.Command, []string, url.Values) ([]T, error) {
	return func(ctx context.Context, client *canvas.Client, _ *cobra.Command, _ []string, query url.Values) ([]T, error) {
		items, _, err := fn(ctx, client, query)
		return items, err
	}
}

func paginatedCourseList[T any](fn func(context.Context, *canvas.Client, string, url.Values) ([]T, canvas.PaginationMeta, error)) func(context.Context, *canvas.Client, *cobra.Command, []string, url.Values) ([]T, error) {
	return func(ctx context.Context, client *canvas.Client, cmd *cobra.Command, _ []string, query url.Values) ([]T, error) {
		courseID, _ := cmd.Flags().GetString("course")
		items, _, err := fn(ctx, client, courseID, query)
		return items, err
	}
}

func simpleCourseList[T any](fn func(context.Context, *canvas.Client, string) ([]T, error)) func(context.Context, *canvas.Client, *cobra.Command, []string, url.Values) ([]T, error) {
	return func(ctx context.Context, client *canvas.Client, cmd *cobra.Command, _ []string, _ url.Values) ([]T, error) {
		courseID, _ := cmd.Flags().GetString("course")
		return fn(ctx, client, courseID)
	}
}

func courseGet[T any](fn func(context.Context, *canvas.Client, string, string) (T, error)) func(context.Context, *canvas.Client, *cobra.Command, []string) (T, error) {
	return func(ctx context.Context, client *canvas.Client, cmd *cobra.Command, args []string) (T, error) {
		courseID, _ := cmd.Flags().GetString("course")
		return fn(ctx, client, courseID, args[0])
	}
}

func argGet[T any](fn func(context.Context, *canvas.Client, string) (T, error)) func(context.Context, *canvas.Client, *cobra.Command, []string) (T, error) {
	return func(ctx context.Context, client *canvas.Client, _ *cobra.Command, args []string) (T, error) {
		return fn(ctx, client, args[0])
	}
}

type listCommandSpec[T any] struct {
	use       string
	short     string
	name      string
	args      cobra.PositionalArgs
	flags     []cliFlagSpec
	required  []string
	query     func(*cobra.Command, url.Values)
	fetch     func(context.Context, *canvas.Client, *cobra.Command, []string, url.Values) ([]T, error)
	transform func(*cobra.Command, []T) []T
	render    func(io.Writer, []T) error
	headers   []string
	columns   []listColumnSpec[T]
	plainErr  bool
}

func newListCommand[T any](spec listCommandSpec[T]) *cobra.Command {
	cmd := &cobra.Command{
		Use:   spec.use,
		Short: spec.short,
		Args:  spec.args,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			client, err := getClientFromContext(ctx)
			if err != nil {
				return err
			}
			cfg := GetConfig(ctx)
			for _, name := range spec.required {
				v, _ := cmd.Flags().GetString(name)
				if v == "" {
					return fmt.Errorf("--%s is required", name)
				}
			}
			jsonMode := isJSONMode(cmd)

			query := url.Values{}
			for _, flag := range spec.flags {
				if flag.queryKey == "" {
					continue
				}
				if flag.kind == boolCLIFlag {
					if v, _ := cmd.Flags().GetBool(flag.name); v {
						query.Add(flag.queryKey, flag.queryValue)
					}
					continue
				}
				v, _ := cmd.Flags().GetString(flag.name)
				if v == "" {
					continue
				}
				if flag.csv {
					for _, part := range splitCSV(v) {
						query.Add(flag.queryKey, part)
					}
				} else {
					query.Set(flag.queryKey, v)
				}
			}
			if spec.query != nil {
				spec.query(cmd, query)
			}

			items, err := spec.fetch(ctx, client, cmd, args, query)
			if err != nil {
				if spec.plainErr && !jsonMode {
					return err
				}
				return writeError(cmd.OutOrStdout(), cfg, err, spec.name, jsonMode)
			}
			if spec.transform != nil {
				items = spec.transform(cmd, items)
			}

			return writeOutput(cmd.OutOrStdout(), cfg, items, spec.name, jsonMode, func(w io.Writer) error {
				if spec.render != nil {
					return spec.render(w, items)
				}
				if len(spec.headers) == 0 {
					var buf bytes.Buffer
					for _, item := range items {
						values := make([]string, 0, len(spec.columns))
						for _, col := range spec.columns {
							values = append(values, col.value(item))
						}
						for i, value := range values {
							if i > 0 {
								buf.WriteByte('\t')
							}
							buf.WriteString(value)
						}
						buf.WriteByte('\n')
					}
					_, err := w.Write(buf.Bytes())
					return err
				}
				tbl := output.Table{Headers: spec.headers, Rows: make([][]string, 0, len(items))}
				for _, item := range items {
					row := make([]string, 0, len(spec.columns))
					for _, col := range spec.columns {
						row = append(row, col.value(item))
					}
					tbl.Rows = append(tbl.Rows, row)
				}
				return tbl.Render(w, cfg.OutputNoColor)
			})
		},
	}
	for _, flag := range spec.flags {
		if flag.kind == boolCLIFlag {
			cmd.Flags().Bool(flag.name, false, flag.usage)
		} else {
			cmd.Flags().String(flag.name, "", flag.usage)
		}
	}
	cmd.Flags().Bool("json", false, "output JSON envelope")
	return cmd
}

type getCommandSpec[T any] struct {
	use      string
	short    string
	name     string
	args     cobra.PositionalArgs
	flags    []cliFlagSpec
	required []string
	fetch    func(context.Context, *canvas.Client, *cobra.Command, []string) (T, error)
	render   func(io.Writer, T) error
	plainErr bool
}

func newGetCommand[T any](spec getCommandSpec[T]) *cobra.Command {
	cmd := &cobra.Command{
		Use:   spec.use,
		Short: spec.short,
		Args:  spec.args,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			client, err := getClientFromContext(ctx)
			if err != nil {
				return err
			}
			cfg := GetConfig(ctx)
			for _, name := range spec.required {
				v, _ := cmd.Flags().GetString(name)
				if v == "" {
					return fmt.Errorf("--%s is required", name)
				}
			}
			jsonMode := isJSONMode(cmd)

			item, err := spec.fetch(ctx, client, cmd, args)
			if err != nil {
				if spec.plainErr && !jsonMode {
					return err
				}
				return writeError(cmd.OutOrStdout(), cfg, err, spec.name, jsonMode)
			}

			return writeOutput(cmd.OutOrStdout(), cfg, item, spec.name, jsonMode, func(w io.Writer) error {
				return spec.render(w, item)
			})
		},
	}
	for _, flag := range spec.flags {
		if flag.kind == boolCLIFlag {
			cmd.Flags().Bool(flag.name, false, flag.usage)
		} else {
			cmd.Flags().String(flag.name, "", flag.usage)
		}
	}
	cmd.Flags().Bool("json", false, "output JSON envelope")
	return cmd
}

func truncateString(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "..."
}
