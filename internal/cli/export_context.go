package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/spf13/cobra"

	"github.com/thedavidweng/canvas-cli/internal/canvas"
	"github.com/thedavidweng/canvas-cli/internal/output"
)

var allExportSections = []string{
	"course", "tabs", "modules", "assignments", "assignment_groups",
	"files", "folders", "pages", "announcements", "discussions",
	"quizzes", "rubrics", "enrollments", "sections", "calendar_events",
	"submissions", "grades",
}

type ExportContextOpts struct {
	Include     []string
	Since       string
	Concurrency int
}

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

type ExportResult struct {
	Course           json.RawMessage   `json:"course,omitempty"`
	Tabs             []json.RawMessage `json:"tabs,omitempty"`
	Modules          []json.RawMessage `json:"modules,omitempty"`
	Assignments      []json.RawMessage `json:"assignments,omitempty"`
	AssignmentGroups []json.RawMessage `json:"assignment_groups,omitempty"`
	Files            []json.RawMessage `json:"files,omitempty"`
	Folders          []json.RawMessage `json:"folders,omitempty"`
	Pages            []json.RawMessage `json:"pages,omitempty"`
	Announcements    []json.RawMessage `json:"announcements,omitempty"`
	Discussions      []json.RawMessage `json:"discussions,omitempty"`
	Quizzes          []json.RawMessage `json:"quizzes,omitempty"`
	Rubrics          []json.RawMessage `json:"rubrics,omitempty"`
	Enrollments      []json.RawMessage `json:"enrollments,omitempty"`
	Sections         []json.RawMessage `json:"sections,omitempty"`
	CalendarEvents   []json.RawMessage `json:"calendar_events,omitempty"`
	Submissions      []json.RawMessage `json:"submissions,omitempty"`
	Grades           []json.RawMessage `json:"grades,omitempty"`
	ExportMeta       ExportMeta        `json:"_export_meta"`
}

func rawMessagesSize(items []json.RawMessage) int {
	size := 2
	if len(items) > 0 {
		size += len(items) - 1
	}
	for _, item := range items {
		size += len(item)
	}
	return size
}

// MarshalJSON copies already-compact section JSON verbatim, byte-identical to encoding/json.
func (r *ExportResult) MarshalJSON() ([]byte, error) {
	metaBytes, err := json.Marshal(r.ExportMeta)
	if err != nil {
		return nil, err
	}

	capacity := 2 + len("_export_meta") + 3 + len(metaBytes)
	fieldCount := 1
	addSingle := func(name string, raw json.RawMessage) {
		if len(raw) == 0 {
			return
		}
		capacity += len(name) + 3 + len(raw)
		fieldCount++
	}
	addList := func(name string, items []json.RawMessage) {
		if len(items) == 0 {
			return
		}
		capacity += len(name) + 3 + rawMessagesSize(items)
		fieldCount++
	}
	addSingle("course", r.Course)
	addList("tabs", r.Tabs)
	addList("modules", r.Modules)
	addList("assignments", r.Assignments)
	addList("assignment_groups", r.AssignmentGroups)
	addList("files", r.Files)
	addList("folders", r.Folders)
	addList("pages", r.Pages)
	addList("announcements", r.Announcements)
	addList("discussions", r.Discussions)
	addList("quizzes", r.Quizzes)
	addList("rubrics", r.Rubrics)
	addList("enrollments", r.Enrollments)
	addList("sections", r.Sections)
	addList("calendar_events", r.CalendarEvents)
	addList("submissions", r.Submissions)
	addList("grades", r.Grades)
	capacity += fieldCount - 1

	buf := make([]byte, 0, capacity)
	buf = append(buf, '{')
	first := true

	writeName := func(name string) {
		if !first {
			buf = append(buf, ',')
		}
		first = false
		buf = append(buf, '"')
		buf = append(buf, name...)
		buf = append(buf, '"', ':')
	}
	writeSingle := func(name string, raw json.RawMessage) {
		if len(raw) == 0 {
			return
		}
		writeName(name)
		buf = append(buf, raw...)
	}
	writeList := func(name string, items []json.RawMessage) {
		if len(items) == 0 {
			return
		}
		writeName(name)
		buf = append(buf, '[')
		for i, item := range items {
			if i > 0 {
				buf = append(buf, ',')
			}
			buf = append(buf, item...)
		}
		buf = append(buf, ']')
	}

	writeSingle("course", r.Course)
	writeList("tabs", r.Tabs)
	writeList("modules", r.Modules)
	writeList("assignments", r.Assignments)
	writeList("assignment_groups", r.AssignmentGroups)
	writeList("files", r.Files)
	writeList("folders", r.Folders)
	writeList("pages", r.Pages)
	writeList("announcements", r.Announcements)
	writeList("discussions", r.Discussions)
	writeList("quizzes", r.Quizzes)
	writeList("rubrics", r.Rubrics)
	writeList("enrollments", r.Enrollments)
	writeList("sections", r.Sections)
	writeList("calendar_events", r.CalendarEvents)
	writeList("submissions", r.Submissions)
	writeList("grades", r.Grades)

	writeName("_export_meta")
	buf = append(buf, metaBytes...)
	buf = append(buf, '}')
	return buf, nil
}

type authError struct {
	msg string
}

func (e *authError) Error() string { return e.msg }

func isAuthError(err error) bool {
	_, ok := err.(*authError)
	return ok
}

func exportExitCode(result *ExportResult) int {
	if len(result.ExportMeta.SectionsFailed) > 0 {
		return 8
	}
	return 0
}

func scanJSONStringEnd(data []byte, start int) (int, error) {
	if start >= len(data) || data[start] != '"' {
		return 0, errNotJSONObject
	}
	for i := start + 1; i < len(data); {
		idx := bytes.IndexByte(data[i:], '"')
		if idx < 0 {
			return 0, fmt.Errorf("unterminated string")
		}
		quote := i + idx
		backslashes := 0
		for j := quote - 1; j >= i && data[j] == '\\'; j-- {
			backslashes++
		}
		i = quote + 1
		if backslashes%2 == 0 {
			return i, nil
		}
	}
	return 0, fmt.Errorf("unterminated string")
}

func rawJSONKeyEquals(raw []byte, want string) bool {
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return false
	}
	body := raw[1 : len(raw)-1]
	if bytes.IndexByte(body, '\\') < 0 {
		return len(body) == len(want) && string(body) == want
	}
	var key string
	return json.Unmarshal(raw, &key) == nil && key == want
}

var errNotJSONObject = fmt.Errorf("expected JSON object")

func scanTopLevelObject(data []byte, yield func(key, value []byte)) error {
	i := 0
	for i < len(data) && isJSONSpace(data[i]) {
		i++
	}
	if i >= len(data) || data[i] != '{' {
		return errNotJSONObject
	}
	i++
	for {
		for i < len(data) && isJSONSpace(data[i]) {
			i++
		}
		if i >= len(data) {
			return errNotJSONObject
		}
		if data[i] == '}' {
			i++
			for i < len(data) && isJSONSpace(data[i]) {
				i++
			}
			if i != len(data) {
				return errNotJSONObject
			}
			return nil
		}
		if data[i] != '"' {
			return errNotJSONObject
		}
		keyEnd, err := scanJSONStringEnd(data, i)
		if err != nil {
			return err
		}
		key := data[i:keyEnd]
		i = keyEnd
		for i < len(data) && isJSONSpace(data[i]) {
			i++
		}
		if i >= len(data) || data[i] != ':' {
			return errNotJSONObject
		}
		i++
		for i < len(data) && isJSONSpace(data[i]) {
			i++
		}
		if i >= len(data) {
			return errNotJSONObject
		}
		end, err := scanJSONValue(data, i)
		if err != nil || end == i {
			return errNotJSONObject
		}
		valueEnd := end
		for valueEnd > i && isJSONSpace(data[valueEnd-1]) {
			valueEnd--
		}
		yield(key, data[i:valueEnd])
		i = end
		for i < len(data) && isJSONSpace(data[i]) {
			i++
		}
		if i >= len(data) {
			return errNotJSONObject
		}
		switch data[i] {
		case ',':
			i++
		case '}':
			i++
			for i < len(data) && isJSONSpace(data[i]) {
				i++
			}
			if i != len(data) {
				return errNotJSONObject
			}
			return nil
		default:
			return errNotJSONObject
		}
	}
}

func rawJSONKeyEqualsFold(raw []byte, want string) bool {
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return false
	}
	body := raw[1 : len(raw)-1]
	if bytes.IndexByte(body, '\\') >= 0 {
		var key string
		return json.Unmarshal(raw, &key) == nil && strings.EqualFold(key, want)
	}
	if len(body) != len(want) {
		return false
	}
	ascii := true
	for i, c := range body {
		if c >= 0x80 {
			ascii = false
			break
		}
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		w := want[i]
		if w >= 'A' && w <= 'Z' {
			w += 'a' - 'A'
		}
		if c != w {
			return false
		}
	}
	if ascii {
		return true
	}
	return strings.EqualFold(string(body), want)
}

func topLevelUpdatedAt(item json.RawMessage) (value json.RawMessage, typeError bool) {
	if scanTopLevelObject(item, func(key, raw []byte) {
		if !rawJSONKeyEqualsFold(key, "updated_at") {
			return
		}
		if bytes.Equal(raw, []byte("null")) {
			return
		}
		if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
			value = raw
			return
		}
		typeError = true
	}) != nil {
		return nil, false
	}
	return value, typeError
}

func parseDecimalDigits(raw []byte) (int, bool) {
	value := 0
	for _, c := range raw {
		if c < '0' || c > '9' {
			return 0, false
		}
		value = value*10 + int(c-'0')
	}
	return value, true
}

func daysInMonth(year, month int) int {
	switch month {
	case 1, 3, 5, 7, 8, 10, 12:
		return 31
	case 4, 6, 9, 11:
		return 30
	}
	if year%4 == 0 && (year%100 != 0 || year%400 == 0) {
		return 29
	}
	return 28
}

func parseRFC3339Fast(raw []byte) (time.Time, bool) {
	if len(raw) < 20 || raw[4] != '-' || raw[7] != '-' || raw[10] != 'T' || raw[13] != ':' || raw[16] != ':' {
		return time.Time{}, false
	}
	year, ok := parseDecimalDigits(raw[0:4])
	if !ok {
		return time.Time{}, false
	}
	month, ok := parseDecimalDigits(raw[5:7])
	if !ok {
		return time.Time{}, false
	}
	day, ok := parseDecimalDigits(raw[8:10])
	if !ok {
		return time.Time{}, false
	}
	hour, ok := parseDecimalDigits(raw[11:13])
	if !ok {
		return time.Time{}, false
	}
	minute, ok := parseDecimalDigits(raw[14:16])
	if !ok {
		return time.Time{}, false
	}
	second, ok := parseDecimalDigits(raw[17:19])
	if !ok {
		return time.Time{}, false
	}
	if month < 1 || month > 12 || day < 1 || day > daysInMonth(year, month) || hour > 23 || minute > 59 || second > 59 {
		return time.Time{}, false
	}

	i := 19
	nanosecond := 0
	fractionDigits := 0
	if i < len(raw) && raw[i] == '.' {
		i++
		firstDigit := i
		for i < len(raw) && raw[i] >= '0' && raw[i] <= '9' {
			if fractionDigits < 9 {
				nanosecond = nanosecond*10 + int(raw[i]-'0')
			}
			fractionDigits++
			i++
		}
		if i == firstDigit {
			return time.Time{}, false
		}
		for fractionDigits < 9 {
			nanosecond *= 10
			fractionDigits++
		}
	}

	loc := time.UTC
	if i >= len(raw) {
		return time.Time{}, false
	}
	switch raw[i] {
	case 'Z':
		i++
	case '+', '-':
		if i+6 != len(raw) || raw[i+3] != ':' {
			return time.Time{}, false
		}
		zoneHour, ok := parseDecimalDigits(raw[i+1 : i+3])
		if !ok {
			return time.Time{}, false
		}
		zoneMinute, ok := parseDecimalDigits(raw[i+4 : i+6])
		if !ok || zoneHour > 23 || zoneMinute > 59 {
			return time.Time{}, false
		}
		offset := zoneHour*3600 + zoneMinute*60
		if raw[i] == '-' {
			offset = -offset
		}
		loc = time.FixedZone("", offset)
		i += 6
	default:
		return time.Time{}, false
	}
	if i != len(raw) {
		return time.Time{}, false
	}
	return time.Date(year, time.Month(month), day, hour, minute, second, nanosecond, loc), true
}

func parseUpdatedAt(raw json.RawMessage) (time.Time, bool) {
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return time.Time{}, false
	}
	body := raw[1 : len(raw)-1]
	if bytes.IndexByte(body, '\\') >= 0 {
		var encoded string
		if json.Unmarshal(raw, &encoded) != nil {
			return time.Time{}, false
		}
		parsed, err := time.Parse(time.RFC3339, encoded)
		return parsed, err == nil
	}
	if parsed, ok := parseRFC3339Fast(body); ok {
		return parsed, true
	}
	parsed, err := time.Parse(time.RFC3339, string(body))
	return parsed, err == nil
}

func filterSince(items []json.RawMessage, since time.Time) []json.RawMessage {
	if since.IsZero() {
		return items
	}
	var filtered []json.RawMessage
	for _, item := range items {
		rawUpdatedAt, typeError := topLevelUpdatedAt(item)
		if typeError || len(rawUpdatedAt) == 0 {
			filtered = append(filtered, item)
			continue
		}
		t, ok := parseUpdatedAt(rawUpdatedAt)
		if !ok {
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

var errNotJSONArray = fmt.Errorf("expected JSON array")

func isJSONSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

func scanJSONNumber(data []byte, start int) (int, error) {
	i := start
	if i < len(data) && data[i] == '-' {
		i++
	}
	if i >= len(data) {
		return 0, errNotJSONObject
	}
	switch {
	case data[i] == '0':
		i++
	case data[i] >= '1' && data[i] <= '9':
		for i < len(data) && data[i] >= '0' && data[i] <= '9' {
			i++
		}
	default:
		return 0, errNotJSONObject
	}
	if i < len(data) && data[i] == '.' {
		i++
		firstDigit := i
		for i < len(data) && data[i] >= '0' && data[i] <= '9' {
			i++
		}
		if i == firstDigit {
			return 0, errNotJSONObject
		}
	}
	if i < len(data) && (data[i] == 'e' || data[i] == 'E') {
		i++
		if i < len(data) && (data[i] == '+' || data[i] == '-') {
			i++
		}
		firstDigit := i
		for i < len(data) && data[i] >= '0' && data[i] <= '9' {
			i++
		}
		if i == firstDigit {
			return 0, errNotJSONObject
		}
	}
	return i, nil
}

func scanJSONLiteral(data []byte, start int, literal string) (int, error) {
	if len(data)-start < len(literal) || string(data[start:start+len(literal)]) != literal {
		return 0, errNotJSONObject
	}
	return start + len(literal), nil
}

// scanJSONValue returns the index one past the JSON value starting at data[start].
func scanJSONValue(data []byte, start int) (int, error) {
	for start < len(data) && isJSONSpace(data[start]) {
		start++
	}
	if start >= len(data) {
		return 0, fmt.Errorf("unexpected end of JSON value")
	}
	switch c := data[start]; {
	case c == '"':
		return scanJSONStringEnd(data, start)
	case c == 't':
		return scanJSONLiteral(data, start, "true")
	case c == 'f':
		return scanJSONLiteral(data, start, "false")
	case c == 'n':
		return scanJSONLiteral(data, start, "null")
	case c == '-' || (c >= '0' && c <= '9'):
		return scanJSONNumber(data, start)
	case c != '{' && c != '[':
		return 0, errNotJSONObject
	}

	var fixedClosers [8]byte
	closers := fixedClosers[:0]
	if data[start] == '{' {
		closers = append(closers, '}')
	} else {
		closers = append(closers, ']')
	}
	i := start + 1
	for i < len(data) {
		switch data[i] {
		case '"':
			end, err := scanJSONStringEnd(data, i)
			if err != nil {
				return 0, err
			}
			i = end
		case '{':
			closers = append(closers, '}')
			i++
		case '[':
			closers = append(closers, ']')
			i++
		case '}', ']':
			if len(closers) == 0 || data[i] != closers[len(closers)-1] {
				return 0, errNotJSONObject
			}
			closers = closers[:len(closers)-1]
			i++
			if len(closers) == 0 {
				return i, nil
			}
		default:
			i++
		}
	}
	return 0, fmt.Errorf("unexpected end of JSON value")
}

// splitRawJSONArray splits a JSON array body into its top-level elements as
// subslices of data: no per-item copies and no tree decoding.
func splitRawJSONArray(data []byte) ([]json.RawMessage, error) {
	i := 0
	for i < len(data) && isJSONSpace(data[i]) {
		i++
	}
	if i >= len(data) || data[i] != '[' {
		return nil, errNotJSONArray
	}
	i++
	var items []json.RawMessage
	for {
		for i < len(data) && isJSONSpace(data[i]) {
			i++
		}
		if i >= len(data) {
			return nil, errNotJSONArray
		}
		if data[i] == ']' {
			return items, nil
		}
		if len(items) > 0 {
			if data[i] != ',' {
				return nil, errNotJSONArray
			}
			i++
			for i < len(data) && isJSONSpace(data[i]) {
				i++
			}
			if i >= len(data) {
				return nil, errNotJSONArray
			}
		}
		start := i
		end, err := scanJSONValue(data, start)
		if err != nil {
			return nil, err
		}
		if end == start {
			return nil, errNotJSONArray
		}
		i = end
		// trim trailing whitespace from the element slice
		elemEnd := end
		for elemEnd > start && isJSONSpace(data[elemEnd-1]) {
			elemEnd--
		}
		items = append(items, json.RawMessage(data[start:elemEnd]))
	}
}

type rawPageResult struct {
	items        []json.RawMessage
	linkHeader   string
	requestCount int
	err          error
}

func fetchRawPage(ctx context.Context, client *canvas.Client, pageURL, path string, query url.Values, sem chan struct{}) rawPageResult {
	if err := ctx.Err(); err != nil {
		return rawPageResult{err: err}
	}
	if err := acquireSem(ctx, sem); err != nil {
		return rawPageResult{err: err}
	}

	var resp *http.Response
	var reqErr error
	if pageURL != "" {
		resp, reqErr = client.DoURL(ctx, "GET", pageURL, nil)
	} else {
		resp, reqErr = client.Do(ctx, "GET", path, query, nil)
	}
	if reqErr != nil {
		releaseSem(sem)
		return rawPageResult{requestCount: 1, err: reqErr}
	}
	statusCode := resp.StatusCode
	linkHeader := resp.Header.Get("Link")
	body, readErr := io.ReadAll(resp.Body)
	resp.Body.Close()
	releaseSem(sem)

	result := rawPageResult{linkHeader: linkHeader, requestCount: 1}
	if statusCode >= 400 {
		result.err = classifyStatusCode(statusCode)
		return result
	}
	if readErr != nil {
		result.err = fmt.Errorf("decode list response: %w", readErr)
		return result
	}
	pageItems, decodeErr := splitRawJSONArray(body)
	if decodeErr != nil {
		result.err = fmt.Errorf("decode list response: %w", decodeErr)
		return result
	}
	result.items = pageItems
	return result
}

func numberedPageNumber(rawURL string) int {
	u, err := url.Parse(rawURL)
	if err != nil {
		return 0
	}
	page, err := strconv.Atoi(u.Query().Get("page"))
	if err != nil || page < 1 {
		return 0
	}
	return page
}

func numberedPaginationPlan(nextURL, lastURL string) (template *url.URL, absolute bool, startPage, lastPage int, ok bool) {
	lastPage = numberedPageNumber(lastURL)
	if lastPage == 0 {
		return nil, false, 0, 0, false
	}
	u, err := url.Parse(nextURL)
	if err != nil {
		return nil, false, 0, 0, false
	}
	startPage = numberedPageNumber(nextURL)
	if startPage != 2 || startPage > lastPage {
		return nil, false, 0, 0, false
	}
	absolute = u.Scheme != "" && u.Host != ""
	if !absolute && u.Path == "" {
		return nil, false, 0, 0, false
	}
	return u, absolute, startPage, lastPage, true
}

func fetchNumberedRawPages(ctx context.Context, client *canvas.Client, nextURL, lastURL string, sem chan struct{}) (items []json.RawMessage, requestCount int, handled bool, err error) {
	template, absolute, startPage, lastPage, ok := numberedPaginationPlan(nextURL, lastURL)
	if !ok {
		return nil, 0, false, nil
	}
	pageCount := lastPage - startPage + 1
	workers := 4
	if sem != nil {
		workers = cap(sem)
	}
	if workers > 8 {
		workers = 8
	}
	if workers < 1 {
		workers = 1
	}
	if workers > pageCount {
		workers = pageCount
	}

	ctx, cancel := context.WithCancel(ctx)
	chans := make([]chan rawPageResult, pageCount)
	for i := range chans {
		chans[i] = make(chan rawPageResult, 1)
	}
	jobs := make(chan int)
	window := make(chan struct{}, workers)
	var wg sync.WaitGroup
	defer func() {
		cancel()
		wg.Wait()
	}()

	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for page := range jobs {
				u := *template
				q := u.Query()
				q.Set("page", strconv.Itoa(page))
				u.RawQuery = q.Encode()
				var result rawPageResult
				if absolute {
					result = fetchRawPage(ctx, client, u.String(), "", nil, sem)
				} else {
					result = fetchRawPage(ctx, client, "", u.Path, u.Query(), sem)
				}
				select {
				case chans[page-startPage] <- result:
				case <-ctx.Done():
				}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for page := startPage; page <= lastPage; page++ {
			select {
			case <-ctx.Done():
				return
			case window <- struct{}{}:
			}
			select {
			case <-ctx.Done():
				return
			case jobs <- page:
			}
		}
	}()

	for i := 0; i < pageCount; i++ {
		var result rawPageResult
		select {
		case <-ctx.Done():
			return items, requestCount, true, ctx.Err()
		case result = <-chans[i]:
		}
		requestCount += result.requestCount
		if result.err != nil {
			return items, requestCount, true, result.err
		}
		items = append(items, result.items...)
		select {
		case <-window:
		default:
		}
	}
	return items, requestCount, true, nil
}

// fetchListRaw fetches a paginated list endpoint; sem bounds in-flight requests when non-nil.
// Items stream through as json.RawMessage: no per-item tree decode or re-marshal.
func fetchListRaw(ctx context.Context, client *canvas.Client, path string, query url.Values, pageSize int, sem chan struct{}) (items []json.RawMessage, requestCount int, err error) {
	if query == nil {
		query = url.Values{}
	}
	if pageSize > 0 {
		query.Set("per_page", fmt.Sprintf("%d", pageSize))
	}

	var allItems []json.RawMessage
	first := fetchRawPage(ctx, client, "", path, query, sem)
	reqCount := first.requestCount
	if first.err != nil {
		return allItems, reqCount, first.err
	}
	allItems = append(allItems, first.items...)

	nextURL := ""
	if first.linkHeader != "" {
		links := canvas.ParseLinkHeader(first.linkHeader)
		nextURL = links["next"]
		if nextURL != "" {
			if lastURL := links["last"]; lastURL != "" {
				numberedItems, numberedCount, handled, numberedErr := fetchNumberedRawPages(ctx, client, nextURL, lastURL, sem)
				if handled {
					reqCount += numberedCount
					allItems = append(allItems, numberedItems...)
					if numberedErr != nil {
						return allItems, reqCount, numberedErr
					}
					return allItems, reqCount, nil
				}
			}
		}
	}

	for nextURL != "" {
		page := fetchRawPage(ctx, client, nextURL, "", nil, sem)
		reqCount += page.requestCount
		if page.err != nil {
			return allItems, reqCount, page.err
		}
		allItems = append(allItems, page.items...)
		if page.linkHeader == "" {
			break
		}
		nextURL = canvas.ParseLinkHeader(page.linkHeader)["next"]
	}

	return allItems, reqCount, nil
}

func fetchSingleRaw(ctx context.Context, client *canvas.Client, path string, query url.Values, sem chan struct{}) (item json.RawMessage, requestCount int, err error) {
	if err := acquireSem(ctx, sem); err != nil {
		return nil, 0, err
	}
	resp, err := client.Do(ctx, "GET", path, query, nil)
	if err != nil {
		releaseSem(sem)
		return nil, 1, err
	}

	if resp.StatusCode >= 400 {
		resp.Body.Close()
		releaseSem(sem)
		return nil, 1, classifyStatusCode(resp.StatusCode)
	}

	body, readErr := io.ReadAll(resp.Body)
	resp.Body.Close()
	releaseSem(sem)
	if readErr != nil {
		return nil, 1, fmt.Errorf("decode response: %w", readErr)
	}
	item = bytes.TrimSpace(body)
	if !json.Valid(item) {
		return nil, 1, fmt.Errorf("decode response: invalid JSON")
	}
	return item, 1, nil
}

func classifyStatusCode(status int) error {
	if status == 401 {
		return &authError{msg: "API error: status 401"}
	}
	return fmt.Errorf("api error: status %d", status)
}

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
	apply         func(r *ExportResult, items []json.RawMessage)
}

func coursePath(courseID, suffix string) string {
	return fmt.Sprintf("/api/v1/courses/%s%s", courseID, suffix)
}

var listSectionSpecs = []listSectionSpec{
	{
		name: "tabs", sinceFiltered: true,
		path:  func(id string) string { return coursePath(id, "/tabs") },
		apply: func(r *ExportResult, items []json.RawMessage) { r.Tabs = items },
	},
	{
		name: "assignments", sinceFiltered: true,
		path:  func(id string) string { return coursePath(id, "/assignments") },
		query: func(string) url.Values { return url.Values{"order_by": {"due_at"}} },
		apply: func(r *ExportResult, items []json.RawMessage) { r.Assignments = items },
	},
	{
		name:  "assignment_groups",
		path:  func(id string) string { return coursePath(id, "/assignment_groups") },
		apply: func(r *ExportResult, items []json.RawMessage) { r.AssignmentGroups = items },
	},
	{
		name: "files", sinceFiltered: true,
		path:  func(id string) string { return coursePath(id, "/files") },
		apply: func(r *ExportResult, items []json.RawMessage) { r.Files = items },
	},
	{
		name:  "folders",
		path:  func(id string) string { return coursePath(id, "/folders") },
		apply: func(r *ExportResult, items []json.RawMessage) { r.Folders = items },
	},
	{
		name: "announcements", sinceFiltered: true,
		path: func(string) string { return "/api/v1/announcements" },
		query: func(id string) url.Values {
			return url.Values{"context_codes[]": {fmt.Sprintf("course_%s", id)}}
		},
		apply: func(r *ExportResult, items []json.RawMessage) { r.Announcements = items },
	},
	{
		name: "discussions", sinceFiltered: true,
		path:  func(id string) string { return coursePath(id, "/discussion_topics") },
		query: func(string) url.Values { return url.Values{"only_announcements": {"false"}} },
		apply: func(r *ExportResult, items []json.RawMessage) { r.Discussions = items },
	},
	{
		name: "quizzes", sinceFiltered: true,
		path:  func(id string) string { return coursePath(id, "/quizzes") },
		apply: func(r *ExportResult, items []json.RawMessage) { r.Quizzes = items },
	},
	{
		name:  "rubrics",
		path:  func(id string) string { return coursePath(id, "/rubrics") },
		apply: func(r *ExportResult, items []json.RawMessage) { r.Rubrics = items },
	},
	{
		name:  "enrollments",
		path:  func(id string) string { return coursePath(id, "/enrollments") },
		apply: func(r *ExportResult, items []json.RawMessage) { r.Enrollments = items },
	},
	{
		name:  "sections",
		path:  func(id string) string { return coursePath(id, "/sections") },
		apply: func(r *ExportResult, items []json.RawMessage) { r.Sections = items },
	},
	{
		name: "calendar_events", sinceFiltered: true,
		path: func(string) string { return "/api/v1/calendar_events" },
		query: func(id string) url.Values {
			return url.Values{"context_codes[]": {fmt.Sprintf("course_%s", id)}}
		},
		apply: func(r *ExportResult, items []json.RawMessage) { r.CalendarEvents = items },
	},
	{
		name: "submissions", sinceFiltered: true,
		path:  func(id string) string { return coursePath(id, "/students/submissions") },
		query: func(string) url.Values { return url.Values{"student_ids[]": {"all"}} },
		apply: func(r *ExportResult, items []json.RawMessage) { r.Submissions = items },
	},
	{
		name: "grades",
		path: func(id string) string { return coursePath(id, "/enrollments") },
		query: func(string) url.Values {
			return url.Values{"user_id[]": {"self"}, "include[]": {"total_scores"}}
		},
		apply: func(r *ExportResult, items []json.RawMessage) { r.Grades = items },
	},
}

var listSectionSpecByName = func() map[string]*listSectionSpec {
	specs := make(map[string]*listSectionSpec, len(listSectionSpecs))
	for i := range listSectionSpecs {
		specs[listSectionSpecs[i].name] = &listSectionSpecs[i]
	}
	return specs
}()

func findSpec(name string) *listSectionSpec {
	return listSectionSpecByName[name]
}

func fetchListSection(ctx context.Context, client *canvas.Client, spec *listSectionSpec, courseID string, since time.Time, sem chan struct{}) (items []json.RawMessage, reqCount int, err error) {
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
	items  []json.RawMessage
	single json.RawMessage
	err    error
}

// exportState coordinates the concurrent fetchers.
type exportState struct {
	sem         chan struct{}
	modulesDone chan struct{}
	modules     []json.RawMessage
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

func ExportContext(ctx context.Context, client *canvas.Client, courseID string, opts ExportContextOpts) (*ExportResult, error) {
	start := time.Now()

	sections := opts.Include
	if len(sections) == 0 {
		sections = allExportSections
	}
	// Dedupe while preserving order: duplicate sections would double-fetch and
	// double-close the modulesDone channel.
	seen := make(map[string]bool, len(sections))
	deduped := make([]string, 0, len(sections))
	for _, s := range sections {
		if !seen[s] {
			seen[s] = true
			deduped = append(deduped, s)
		}
	}
	sections = deduped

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

// moduleProbe is the narrow shape used to decide whether a module needs its items fetched separately.
type moduleProbe struct {
	ID         json.RawMessage `json:"id"`
	Items      json.RawMessage `json:"items"`
	ItemsCount float64         `json:"items_count"`
}

// moduleNeedsItems mirrors the legacy tree-based heuristic for fetching module items.
func moduleNeedsItems(probe moduleProbe) (moduleID int, ok bool) {
	if probe.ItemsCount <= 0 {
		return 0, false
	}
	if len(probe.ID) == 0 {
		return 0, false
	}
	var idFloat float64
	if err := json.Unmarshal(probe.ID, &idFloat); err != nil {
		return 0, false
	}
	trimmed := bytes.TrimSpace(probe.Items)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		inner := bytes.TrimSpace(trimmed[1:])
		if len(inner) > 0 && inner[0] != ']' {
			return 0, false // non-empty inline items array
		}
		// Empty (possibly whitespace-padded) array: legacy fanned out.
	}
	// Missing, empty, or non-array items value: legacy treated all as absent.
	return int(idFloat), true
}

func appendRawMessageList(dst []byte, items []json.RawMessage) []byte {
	if items == nil {
		return append(dst, "null"...)
	}
	dst = append(dst, '[')
	for i, item := range items {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = append(dst, item...)
	}
	return append(dst, ']')
}

// injectModuleItems merges fetched item bytes into the module object.
func injectModuleItems(module json.RawMessage, items []json.RawMessage) json.RawMessage {
	data := bytes.TrimSpace(module)
	itemBytes := len("null")
	if items != nil {
		itemBytes = rawMessagesSize(items)
	}
	out := make([]byte, 0, len(data)+len(`"items":`)+itemBytes)
	out = append(out, '{')
	wroteField := false
	wroteItems := false
	if scanTopLevelObject(data, func(key, value []byte) {
		isItems := rawJSONKeyEquals(key, "items")
		if isItems && wroteItems {
			return
		}
		if wroteField {
			out = append(out, ',')
		}
		wroteField = true
		if isItems {
			out = append(out, `"items":`...)
			out = appendRawMessageList(out, items)
			wroteItems = true
			return
		}
		out = append(out, key...)
		out = append(out, ':')
		out = append(out, value...)
	}) != nil {
		return module
	}
	if !wroteItems {
		if wroteField {
			out = append(out, ',')
		}
		out = append(out, `"items":`...)
		out = appendRawMessageList(out, items)
	}
	out = append(out, '}')
	return out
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
		var probe moduleProbe
		if err := json.Unmarshal(item, &probe); err != nil {
			continue
		}
		if moduleID, ok := moduleNeedsItems(probe); ok {
			pending = append(pending, itemFetch{index: i, moduleID: moduleID})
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
			items[pf.index] = injectModuleItems(items[pf.index], modItems)
		}(pf)
	}
	wg.Wait()

	filtered := filterSince(items, since)
	slot.items = filtered
	state.modules = filtered
	return nil
}

// urlProbe is the narrow shape used to find a page stub's URL slug.
type urlProbe struct {
	URL string `json:"url"`
}

// fetchPagesSection fetches the page list then each page body concurrently;
// on list failure it falls back to page URLs extracted from module items.
func fetchPagesSection(ctx context.Context, client *canvas.Client, courseID string, since time.Time, state *exportState, slot *sectionSlot) error {
	pages, reqCount, err := fetchListRaw(ctx, client, coursePath(courseID, "/pages"), nil, 100, state.sem)
	state.reqCount.Add(int64(reqCount))
	if err != nil {
		if isAuthError(classifyError(err)) {
			return classifyError(err)
		}
		<-state.modulesDone
		if len(state.modules) > 0 {
			return fetchPagesFromModules(ctx, client, courseID, since, state, slot)
		}
		return classifyError(err)
	}

	fullPages := make([]json.RawMessage, len(pages))
	var wg sync.WaitGroup
	for i, p := range pages {
		var probe urlProbe
		if err := json.Unmarshal(p, &probe); err != nil || probe.URL == "" {
			fullPages[i] = p
			continue
		}
		wg.Add(1)
		go func(i int, stub json.RawMessage, pageURL string) {
			defer wg.Done()
			page, rc, err := fetchSingleRaw(ctx, client, fmt.Sprintf("/api/v1/courses/%s/pages/%s", courseID, pageURL), nil, state.sem)
			state.reqCount.Add(int64(rc))
			if err != nil {
				fullPages[i] = stub
				return
			}
			fullPages[i] = page
		}(i, p, probe.URL)
	}
	wg.Wait()

	slot.items = filterSince(fullPages, since)
	return nil
}

// moduleItemsProbe / moduleItemProbe are the narrow shapes used to extract
// page references from module items in the pages-list fallback path.
type moduleItemsProbe struct {
	Items []json.RawMessage `json:"items"`
}

type moduleItemProbe struct {
	Type    string `json:"type"`
	PageURL string `json:"page_url"`
}

// fetchPagesFromModules extracts page URLs from module items and fetches each page individually.
func fetchPagesFromModules(ctx context.Context, client *canvas.Client, courseID string, since time.Time, state *exportState, slot *sectionSlot) error {
	seen := make(map[string]bool)
	type pageRef struct {
		url  string
		stub json.RawMessage
	}
	var refs []pageRef

	for _, mod := range state.modules {
		var modProbe moduleItemsProbe
		if err := json.Unmarshal(mod, &modProbe); err != nil {
			continue
		}
		for _, item := range modProbe.Items {
			var it moduleItemProbe
			if err := json.Unmarshal(item, &it); err != nil {
				continue
			}
			if it.Type != "Page" {
				continue
			}
			if it.PageURL == "" || seen[it.PageURL] {
				continue
			}
			seen[it.PageURL] = true
			refs = append(refs, pageRef{url: it.PageURL, stub: item})
		}
	}

	fullPages := make([]json.RawMessage, len(refs))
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
