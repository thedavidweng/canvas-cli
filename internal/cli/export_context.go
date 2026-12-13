package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/spf13/cobra"

	"github.com/thedavidweng/canvas-cli/internal/canvas"
	"github.com/thedavidweng/canvas-cli/internal/output"
)

// allExportSections lists every section the export-context command can fetch.
var allExportSections = []string{
	"course", "tabs", "modules", "assignments", "assignment_groups",
	"files", "folders", "pages", "announcements", "discussions",
	"quizzes", "rubrics", "enrollments", "sections", "calendar_events",
	"submissions", "grades",
}

// ExportContextOpts controls which sections to fetch and filtering behavior.
type ExportContextOpts struct {
	Include     []string
	Since       string
	Concurrency int
}

// ExportMeta holds metadata about the export run.
type ExportMeta struct {
	GeneratedAt       string   `json:"generated_at"`
	CourseID          string   `json:"course_id"`
	SectionsRequested []string `json:"sections_requested"`
	SectionsSucceeded []string `json:"sections_succeeded"`
	SectionsFailed    []string `json:"sections_failed,omitempty"`
	Warnings          []string `json:"warnings,omitempty"`
	RequestCount      int      `json:"request_count"`
	DurationMS        int64    `json:"duration_ms"`
}

// ExportResult is the top-level JSON shape for the export.
type ExportResult struct {
	Course           any        `json:"course,omitempty"`
	Tabs             []any      `json:"tabs,omitempty"`
	Modules          []any      `json:"modules,omitempty"`
	Assignments      []any      `json:"assignments,omitempty"`
	AssignmentGroups []any      `json:"assignment_groups,omitempty"`
	Files            []any      `json:"files,omitempty"`
	Folders          []any      `json:"folders,omitempty"`
	Pages            []any      `json:"pages,omitempty"`
	Announcements    []any      `json:"announcements,omitempty"`
	Discussions      []any      `json:"discussions,omitempty"`
	Quizzes          []any      `json:"quizzes,omitempty"`
	Rubrics          []any      `json:"rubrics,omitempty"`
	Enrollments      []any      `json:"enrollments,omitempty"`
	Sections         []any      `json:"sections,omitempty"`
	CalendarEvents   []any      `json:"calendar_events,omitempty"`
	Submissions      []any      `json:"submissions,omitempty"`
	Grades           []any      `json:"grades,omitempty"`
	ExportMeta       ExportMeta `json:"_export_meta"`
}

// authError is used to distinguish 401 errors that should abort the export.
type authError struct {
	msg string
}

func (e *authError) Error() string { return e.msg }

func isAuthError(err error) bool {
	_, ok := err.(*authError)
	return ok
}

// exportExitCode returns 0 if all sections succeeded, 8 if any failed.
func exportExitCode(result *ExportResult) int {
	if len(result.ExportMeta.SectionsFailed) > 0 {
		return 8
	}
	return 0
}

// filterSince filters a slice of items by the updated_at field.
func filterSince(items []any, since time.Time) []any {
	if since.IsZero() {
		return items
	}
	var filtered []any
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			filtered = append(filtered, item)
			continue
		}
		updatedAt, exists := m["updated_at"]
		if !exists {
			filtered = append(filtered, item)
			continue
		}
		dateStr, ok := updatedAt.(string)
		if !ok {
			filtered = append(filtered, item)
			continue
		}
		t, err := time.Parse(time.RFC3339, dateStr)
		if err != nil {
			filtered = append(filtered, item)
			continue
		}
		if !t.Before(since) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func acquireSem(ctx context.Context, sem chan struct{}) error {
	if sem == nil {
		return nil
	}
	select {
	case sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func releaseSem(sem chan struct{}) {
	if sem != nil {
		<-sem
	}
}

// fetchListRaw fetches a paginated list endpoint, following Link headers as
// opaque absolute URLs. sem bounds in-flight requests when non-nil.
func fetchListRaw(ctx context.Context, client *canvas.Client, path string, query url.Values, pageSize int, sem chan struct{}) (items []any, requestCount int, err error) {
	if query == nil {
		query = url.Values{}
	}
	if pageSize > 0 {
		query.Set("per_page", fmt.Sprintf("%d", pageSize))
	}

	var allItems []any
	reqCount := 0
	nextURL := ""

	for {
		if err := ctx.Err(); err != nil {
			return allItems, reqCount, err
		}
		if err := acquireSem(ctx, sem); err != nil {
			return allItems, reqCount, err
		}

		var resp *http.Response
		var reqErr error
		if nextURL != "" {
			resp, reqErr = client.DoURL(ctx, "GET", nextURL, nil)
		} else {
			resp, reqErr = client.Do(ctx, "GET", path, query, nil)
		}
		if reqErr != nil {
			releaseSem(sem)
			return allItems, reqCount + 1, reqErr
		}
		statusCode := resp.StatusCode
		linkHeader := resp.Header.Get("Link")
		var pageItems []any
		decodeErr := json.NewDecoder(resp.Body).Decode(&pageItems)
		resp.Body.Close()
		releaseSem(sem)
		reqCount++

		if statusCode >= 400 {
			return allItems, reqCount, classifyStatusCode(statusCode)
		}
		if decodeErr != nil {
			return allItems, reqCount, fmt.Errorf("decode list response: %w", decodeErr)
		}

		allItems = append(allItems, pageItems...)

		if linkHeader == "" {
			break
		}
		links := canvas.ParseLinkHeader(linkHeader)
		next, ok := links["next"]
		if !ok || next == "" {
			break
		}
		nextURL = next
	}

	return allItems, reqCount, nil
}

// fetchSingleRaw fetches a single resource and returns it as map[string]any.
func fetchSingleRaw(ctx context.Context, client *canvas.Client, path string, query url.Values, sem chan struct{}) (item map[string]any, requestCount int, err error) {
	if err := acquireSem(ctx, sem); err != nil {
		return nil, 0, err
	}
	resp, err := client.Do(ctx, "GET", path, query, nil)
	if err != nil {
		releaseSem(sem)
		return nil, 1, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		releaseSem(sem)
		return nil, 1, classifyStatusCode(resp.StatusCode)
	}

	if err := json.NewDecoder(resp.Body).Decode(&item); err != nil {
		releaseSem(sem)
		return nil, 1, fmt.Errorf("decode response: %w", err)
	}
	releaseSem(sem)
	return item, 1, nil
}

// classifyStatusCode returns an authError for 401, or a generic error.
func classifyStatusCode(status int) error {
	if status == 401 {
		return &authError{msg: "API error: status 401"}
	}
	return fmt.Errorf("api error: status %d", status)
}

// classifyError inspects an error and returns an authError for 401s.
func classifyError(err error) error {
	if err == nil {
		return nil
	}
	errMsg := err.Error()
	if strings.Contains(errMsg, "status 401") {
		return &authError{msg: errMsg}
	}
	return err
}

// listSectionSpec describes a uniform paginated list section declaratively.
type listSectionSpec struct {
	name          string
	path          func(courseID string) string
	query         func(courseID string) url.Values
	sinceFiltered bool
	apply         func(r *ExportResult, items []any)
}

func coursePath(courseID, suffix string) string {
	return fmt.Sprintf("/api/v1/courses/%s%s", courseID, suffix)
}

var listSectionSpecs = []listSectionSpec{
	{
		name: "tabs", sinceFiltered: true,
		path:  func(id string) string { return coursePath(id, "/tabs") },
		apply: func(r *ExportResult, items []any) { r.Tabs = items },
	},
	{
		name: "assignments", sinceFiltered: true,
		path:  func(id string) string { return coursePath(id, "/assignments") },
		query: func(string) url.Values { return url.Values{"order_by": {"due_at"}} },
		apply: func(r *ExportResult, items []any) { r.Assignments = items },
	},
	{
		name:  "assignment_groups",
		path:  func(id string) string { return coursePath(id, "/assignment_groups") },
		apply: func(r *ExportResult, items []any) { r.AssignmentGroups = items },
	},
	{
		name: "files", sinceFiltered: true,
		path:  func(id string) string { return coursePath(id, "/files") },
		apply: func(r *ExportResult, items []any) { r.Files = items },
	},
	{
		name:  "folders",
		path:  func(id string) string { return coursePath(id, "/folders") },
		apply: func(r *ExportResult, items []any) { r.Folders = items },
	},
	{
		name: "announcements", sinceFiltered: true,
		path: func(string) string { return "/api/v1/announcements" },
		query: func(id string) url.Values {
			return url.Values{"context_codes[]": {fmt.Sprintf("course_%s", id)}}
		},
		apply: func(r *ExportResult, items []any) { r.Announcements = items },
	},
	{
		name: "discussions", sinceFiltered: true,
		path:  func(id string) string { return coursePath(id, "/discussion_topics") },
		query: func(string) url.Values { return url.Values{"only_announcements": {"false"}} },
		apply: func(r *ExportResult, items []any) { r.Discussions = items },
	},
	{
		name: "quizzes", sinceFiltered: true,
		path:  func(id string) string { return coursePath(id, "/quizzes") },
		apply: func(r *ExportResult, items []any) { r.Quizzes = items },
	},
	{
		name:  "rubrics",
		path:  func(id string) string { return coursePath(id, "/rubrics") },
		apply: func(r *ExportResult, items []any) { r.Rubrics = items },
	},
	{
		name:  "enrollments",
		path:  func(id string) string { return coursePath(id, "/enrollments") },
		apply: func(r *ExportResult, items []any) { r.Enrollments = items },
	},
	{
		name:  "sections",
		path:  func(id string) string { return coursePath(id, "/sections") },
		apply: func(r *ExportResult, items []any) { r.Sections = items },
	},
	{
		name: "calendar_events", sinceFiltered: true,
		path: func(string) string { return "/api/v1/calendar_events" },
		query: func(id string) url.Values {
			return url.Values{"context_codes[]": {fmt.Sprintf("course_%s", id)}}
		},
		apply: func(r *ExportResult, items []any) { r.CalendarEvents = items },
	},
	{
		name: "submissions", sinceFiltered: true,
		path:  func(id string) string { return coursePath(id, "/students/submissions") },
		query: func(string) url.Values { return url.Values{"student_ids[]": {"all"}} },
		apply: func(r *ExportResult, items []any) { r.Submissions = items },
	},
	{
		name: "grades",
		path: func(id string) string { return coursePath(id, "/enrollments") },
		query: func(string) url.Values {
			return url.Values{"user_id[]": {"self"}, "include[]": {"total_scores"}}
		},
		apply: func(r *ExportResult, items []any) { r.Grades = items },
	},
}

func findSpec(name string) *listSectionSpec {
	for i := range listSectionSpecs {
		if listSectionSpecs[i].name == name {
			return &listSectionSpecs[i]
		}
	}
	return nil
}

// fetchListSection fetches one uniform list section per its spec.
func fetchListSection(ctx context.Context, client *canvas.Client, spec *listSectionSpec, courseID string, since time.Time, sem chan struct{}) (items []any, reqCount int, err error) {
	var query url.Values
	if spec.query != nil {
		query = spec.query(courseID)
	}
	items, reqCount, err = fetchListRaw(ctx, client, spec.path(courseID), query, 100, sem)
	if err != nil {
		return nil, reqCount, classifyError(err)
	}
	if spec.sinceFiltered {
		items = filterSince(items, since)
	}
	return items, reqCount, nil
}

// sectionSlot is an indexed result slot for one section, giving deterministic
// output ordering regardless of completion order.
type sectionSlot struct {
	items  []any
	single map[string]any
	err    error
}

// exportState coordinates the concurrent fetchers.
type exportState struct {
	sem         chan struct{}
	modulesDone chan struct{}
	modules     []any
	reqCount    atomic.Int64
}

func clampConcurrency(n int) int {
	if n <= 0 {
		return 4
	}
	if n > 8 {
		return 8
	}
	return n
}

// ExportContext fetches multiple Canvas API endpoints and returns an aggregated result.
func ExportContext(ctx context.Context, client *canvas.Client, courseID string, opts ExportContextOpts) (*ExportResult, error) {
	start := time.Now()

	sections := opts.Include
	if len(sections) == 0 {
		sections = allExportSections
	}

	var sinceTime time.Time
	if opts.Since != "" {
		var err error
		sinceTime, err = time.Parse(time.RFC3339, opts.Since)
		if err != nil {
			return nil, fmt.Errorf("invalid --since value: %w", err)
		}
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	state := &exportState{
		sem:         make(chan struct{}, clampConcurrency(opts.Concurrency)),
		modulesDone: make(chan struct{}),
	}

	slots := make([]sectionSlot, len(sections))
	var mu sync.Mutex
	var authErr error

	recordAuth := func(err error) {
		mu.Lock()
		if authErr == nil {
			authErr = err
		}
		mu.Unlock()
		cancel()
	}

	// Fetch course first when requested, so broken auth aborts on request #1.
	for i, section := range sections {
		if section != "course" {
			continue
		}
		err := fetchCourseSection(ctx, client, courseID, state, &slots[i])
		if err != nil && isAuthError(err) {
			return nil, err
		}
		break
	}

	hasModules := slices.Contains(sections, "modules")
	if !hasModules {
		close(state.modulesDone)
	}

	var wg sync.WaitGroup
	for i, section := range sections {
		if section == "course" {
			continue
		}
		wg.Add(1)
		go func(i int, section string) {
			defer wg.Done()
			err := runSection(ctx, client, courseID, section, sinceTime, state, &slots[i])
			if err != nil {
				slots[i].err = err
				if isAuthError(err) {
					recordAuth(err)
				}
			}
		}(i, section)
	}
	wg.Wait()

	if authErr != nil {
		return nil, authErr
	}

	result := &ExportResult{}
	meta := ExportMeta{
		GeneratedAt:       start.UTC().Format(time.RFC3339),
		CourseID:          courseID,
		SectionsRequested: sections,
	}

	for i, section := range sections {
		slot := slots[i]
		if slot.err != nil {
			meta.SectionsFailed = append(meta.SectionsFailed, section)
			meta.Warnings = append(meta.Warnings, fmt.Sprintf("%s: %s", section, slot.err.Error()))
			continue
		}
		meta.SectionsSucceeded = append(meta.SectionsSucceeded, section)
		if section == "course" {
			if slot.single != nil {
				result.Course = slot.single
			}
			continue
		}
		if len(slot.items) == 0 {
			continue
		}
		if section == "modules" {
			result.Modules = slot.items
		} else if section == "pages" {
			result.Pages = slot.items
		} else if spec := findSpec(section); spec != nil {
			spec.apply(result, slot.items)
		}
	}

	meta.RequestCount = int(state.reqCount.Load())
	dur := time.Since(start).Milliseconds()
	if dur == 0 && meta.RequestCount > 0 {
		dur = 1
	}
	meta.DurationMS = dur
	result.ExportMeta = meta

	return result, nil
}

func fetchCourseSection(ctx context.Context, client *canvas.Client, courseID string, state *exportState, slot *sectionSlot) error {
	query := url.Values{
		"include[]": {"term", "total_scores"},
	}
	course, reqCount, err := fetchSingleRaw(ctx, client, coursePath(courseID, ""), query, state.sem)
	state.reqCount.Add(int64(reqCount))
	if err != nil {
		slot.err = classifyError(err)
		return slot.err
	}
	slot.single = course
	return nil
}

func runSection(ctx context.Context, client *canvas.Client, courseID, section string, since time.Time, state *exportState, slot *sectionSlot) error {
	if spec := findSpec(section); spec != nil {
		items, reqCount, err := fetchListSection(ctx, client, spec, courseID, since, state.sem)
		state.reqCount.Add(int64(reqCount))
		if err != nil {
			return err
		}
		slot.items = items
		return nil
	}
	switch section {
	case "modules":
		return fetchModulesSection(ctx, client, courseID, since, state, slot)
	case "pages":
		return fetchPagesSection(ctx, client, courseID, since, state, slot)
	default:
		return fmt.Errorf("unknown section: %s", section)
	}
}

// fetchModulesSection fetches modules, fanning out per-module item fetches
// when Canvas omits inline items.
func fetchModulesSection(ctx context.Context, client *canvas.Client, courseID string, since time.Time, state *exportState, slot *sectionSlot) error {
	defer close(state.modulesDone)

	query := url.Values{
		"include[]": {"items", "content_details"},
	}
	items, reqCount, err := fetchListRaw(ctx, client, coursePath(courseID, "/modules"), query, 100, state.sem)
	state.reqCount.Add(int64(reqCount))
	if err != nil {
		return classifyError(err)
	}

	type itemFetch struct {
		index    int
		moduleID int
	}
	var pending []itemFetch
	for i, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		itemsList, hasItems := m["items"].([]any)
		itemsCountFloat, hasCount := m["items_count"].(float64)
		itemsCount := 0
		if hasCount {
			itemsCount = int(itemsCountFloat)
		}
		moduleIDFloat, ok := m["id"].(float64)
		if (!hasItems || len(itemsList) == 0) && itemsCount > 0 && ok {
			pending = append(pending, itemFetch{index: i, moduleID: int(moduleIDFloat)})
		}
	}

	var wg sync.WaitGroup
	for _, pf := range pending {
		wg.Add(1)
		go func(pf itemFetch) {
			defer wg.Done()
			modItems, rc, modErr := fetchListRaw(ctx, client, fmt.Sprintf("/api/v1/courses/%s/modules/%d/items", courseID, pf.moduleID), nil, 100, state.sem)
			state.reqCount.Add(int64(rc))
			if modErr != nil {
				return
			}
			m, ok := items[pf.index].(map[string]any)
			if !ok {
				return
			}
			m["items"] = modItems
		}(pf)
	}
	wg.Wait()

	filtered := filterSince(items, since)
	slot.items = filtered
	state.modules = filtered
	return nil
}

// fetchPagesSection fetches the page list then each page body concurrently;
// on list failure it falls back to page URLs extracted from module items.
func fetchPagesSection(ctx context.Context, client *canvas.Client, courseID string, since time.Time, state *exportState, slot *sectionSlot) error {
	pages, reqCount, err := fetchListRaw(ctx, client, coursePath(courseID, "/pages"), nil, 100, state.sem)
	state.reqCount.Add(int64(reqCount))
	if err != nil {
		<-state.modulesDone
		if len(state.modules) > 0 {
			return fetchPagesFromModules(ctx, client, courseID, since, state, slot)
		}
		return classifyError(err)
	}

	fullPages := make([]any, len(pages))
	var wg sync.WaitGroup
	for i, p := range pages {
		m, ok := p.(map[string]any)
		if !ok {
			fullPages[i] = p
			continue
		}
		pageURL, _ := m["url"].(string)
		if pageURL == "" {
			fullPages[i] = p
			continue
		}
		wg.Add(1)
		go func(i int, stub any, pageURL string) {
			defer wg.Done()
			page, rc, err := fetchSingleRaw(ctx, client, fmt.Sprintf("/api/v1/courses/%s/pages/%s", courseID, pageURL), nil, state.sem)
			state.reqCount.Add(int64(rc))
			if err != nil {
				fullPages[i] = stub
				return
			}
			fullPages[i] = page
		}(i, p, pageURL)
	}
	wg.Wait()

	slot.items = filterSince(fullPages, since)
	return nil
}

// fetchPagesFromModules extracts page URLs from module items and fetches each page individually.
func fetchPagesFromModules(ctx context.Context, client *canvas.Client, courseID string, since time.Time, state *exportState, slot *sectionSlot) error {
	seen := make(map[string]bool)
	type pageRef struct {
		url  string
		stub any
	}
	var refs []pageRef

	for _, mod := range state.modules {
		m, ok := mod.(map[string]any)
		if !ok {
			continue
		}
		items, ok := m["items"].([]any)
		if !ok {
			continue
		}
		for _, item := range items {
			it, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if it["type"] != "Page" {
				continue
			}
			pageURL, _ := it["page_url"].(string)
			if pageURL == "" || seen[pageURL] {
				continue
			}
			seen[pageURL] = true
			refs = append(refs, pageRef{url: pageURL, stub: it})
		}
	}

	fullPages := make([]any, len(refs))
	var wg sync.WaitGroup
	for i, ref := range refs {
		wg.Add(1)
		go func(i int, ref pageRef) {
			defer wg.Done()
			page, rc, err := fetchSingleRaw(ctx, client, fmt.Sprintf("/api/v1/courses/%s/pages/%s", courseID, ref.url), nil, state.sem)
			state.reqCount.Add(int64(rc))
			if err != nil {
				fullPages[i] = ref.stub
				return
			}
			fullPages[i] = page
		}(i, ref)
	}
	wg.Wait()

	slot.items = filterSince(fullPages, since)
	return nil
}

// newCoursesExportContextCmd returns `courses export-context`.
func newCoursesExportContextCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "export-context",
		Short: "Export course context to JSON",
		Long: `Aggregates data from multiple Canvas API endpoints into a single JSON output
for offline review and agent consumption. Sections are fetched concurrently with
a bounded number of in-flight requests (--concurrency, default 4) and error
isolation — a failure in one section does not abort others. A 401 aborts the
export and cancels remaining requests.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := GetConfig(cmd.Context())
			if cfg == nil {
				return fmt.Errorf("no config loaded")
			}

			courseID, _ := cmd.Flags().GetString("course")
			if courseID == "" {
				return fmt.Errorf("--course is required")
			}

			jsonMode, _ := cmd.Flags().GetBool("json")
			outPath, _ := cmd.Flags().GetString("out")
			includeStr, _ := cmd.Flags().GetString("include")
			since, _ := cmd.Flags().GetString("since")
			concurrency, _ := cmd.Flags().GetInt("concurrency")

			var include []string
			if includeStr != "" {
				include = strings.Split(includeStr, ",")
			}

			client := newClientFromCfg(cfg)
			result, err := ExportContext(cmd.Context(), client, courseID, ExportContextOpts{
				Include:     include,
				Since:       since,
				Concurrency: concurrency,
			})
			if err != nil {
				if jsonMode {
					env := output.NewError(&canvas.ErrorInfo{
						Code:     "CANVAS_AUTH_ERROR",
						Message:  err.Error(),
						Category: "auth",
					}, "courses.export-context")
					return writeEnvelope(cmd.OutOrStdout(), cfg, &env)
				}
				return err
			}

			w := cmd.OutOrStdout()
			if outPath != "" {
				f, fileErr := os.Create(outPath)
				if fileErr != nil {
					return fmt.Errorf("create output file: %w", fileErr)
				}
				defer f.Close()
				w = f
			}

			if jsonMode {
				env := output.NewSuccess(result, "courses.export-context", canvas.Meta{
					Profile:      cfg.Profile,
					BaseURL:      cfg.BaseURL,
					DurationMS:   result.ExportMeta.DurationMS,
					RequestCount: result.ExportMeta.RequestCount,
					Warnings:     result.ExportMeta.Warnings,
				})
				return writeEnvelope(w, cfg, &env)
			}

			enc := json.NewEncoder(w)
			enc.SetIndent("", "  ")
			return enc.Encode(result)
		},
	}

	cmd.Flags().Bool("json", false, "output JSON envelope")
	cmd.Flags().String("course", "", "course ID (required)")
	cmd.Flags().String("out", "", "output file path (default: stdout)")
	cmd.Flags().String("include", "", "comma-separated list of sections to include")
	cmd.Flags().String("since", "", "only include items updated after this date (ISO 8601)")
	cmd.Flags().String("download-files", "", "directory to download file attachments into")
	cmd.Flags().Int("concurrency", 4, "max concurrent API requests (1-8; 1 = sequential)")

	return cmd
}
