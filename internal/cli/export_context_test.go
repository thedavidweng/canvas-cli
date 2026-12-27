package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thedavidweng/canvas-cli/internal/canvas"
	"github.com/thedavidweng/canvas-cli/internal/config"
	"github.com/thedavidweng/canvas-cli/internal/testutil"
)

// mustUnmarshalMap decodes a raw item into a map for assertions.
func mustUnmarshalMap(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("item is not a JSON object: %v", err)
	}
	return m
}

// rawItems converts tree-shaped test fixtures into raw items.
func rawItems(t testing.TB, items []any) []json.RawMessage {
	t.Helper()
	out := make([]json.RawMessage, len(items))
	for i, item := range items {
		b, err := json.Marshal(item)
		if err != nil {
			t.Fatalf("marshal fixture: %v", err)
		}
		out[i] = b
	}
	return out
}

// setupExportMock registers all endpoints needed for a full export-context run.
func setupExportMock(mock *testutil.MockCanvas) {
	// Course with term
	mock.On("GET", "/api/v1/courses/1", 200, map[string]any{
		"id":                 "1",
		"name":               "Test Course",
		"course_code":        "TC101",
		"workflow_state":     "available",
		"enrollment_term_id": "1",
		"term": map[string]any{
			"id":   "1",
			"name": "Fall 2026",
		},
	})

	// Tabs
	mock.On("GET", "/api/v1/courses/1/tabs", 200, []map[string]any{
		{"id": "home", "label": "Home", "type": "internal", "html_url": "/courses/1", "full_url": "https://canvas.example.com/courses/1", "position": 1, "visibility": "public"},
		{"id": "modules", "label": "Modules", "type": "internal", "html_url": "/courses/1/modules", "full_url": "https://canvas.example.com/courses/1/modules", "position": 5, "visibility": "public"},
	})

	// Modules
	mock.On("GET", "/api/v1/courses/1/modules", 200, []map[string]any{
		{"id": "10", "name": "Week 1", "position": 1, "published": true, "items_count": 3, "workflow_state": "active", "updated_at": "2026-03-01T00:00:00Z"},
		{"id": "11", "name": "Week 2", "position": 2, "published": true, "items_count": 2, "workflow_state": "active", "updated_at": "2026-05-01T00:00:00Z"},
	})

	// Assignments
	mock.On("GET", "/api/v1/courses/1/assignments", 200, []map[string]any{
		{"id": "100", "name": "Essay 1", "due_at": "2026-03-15T23:59:00Z", "points_possible": 100, "published": true, "updated_at": "2026-02-01T00:00:00Z"},
		{"id": "101", "name": "Essay 2", "due_at": "2026-04-15T23:59:00Z", "points_possible": 100, "published": true, "updated_at": "2026-06-01T00:00:00Z"},
	})

	// Assignment groups
	mock.On("GET", "/api/v1/courses/1/assignment_groups", 200, []map[string]any{
		{"id": "200", "name": "Essays", "position": 1, "group_weight": 50},
	})

	// Files
	mock.On("GET", "/api/v1/courses/1/files", 200, []map[string]any{
		{"id": "300", "display_name": "syllabus.pdf", "filename": "syllabus.pdf", "content_type": "application/pdf", "size": 1024, "updated_at": "2026-01-15T00:00:00Z"},
		{"id": "301", "display_name": "slides.pptx", "filename": "slides.pptx", "content_type": "application/vnd.openxmlformats", "size": 2048, "updated_at": "2026-07-01T00:00:00Z"},
	})

	// Pages list
	mock.On("GET", "/api/v1/courses/1/pages", 200, []map[string]any{
		{"url": "syllabus", "title": "Syllabus", "published": true, "created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-10T00:00:00Z"},
		{"url": "schedule", "title": "Schedule", "published": true, "created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-06-01T00:00:00Z"},
	})
	// Individual pages (with body)
	mock.On("GET", "/api/v1/courses/1/pages/syllabus", 200, map[string]any{
		"url": "syllabus", "title": "Syllabus", "body": "<p>Course syllabus</p>", "published": true,
		"created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-10T00:00:00Z",
	})
	mock.On("GET", "/api/v1/courses/1/pages/schedule", 200, map[string]any{
		"url": "schedule", "title": "Schedule", "body": "<p>Weekly schedule</p>", "published": true,
		"created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-06-01T00:00:00Z",
	})

	// Announcements
	mock.On("GET", "/api/v1/announcements", 200, []map[string]any{
		{"id": "400", "title": "Welcome", "message": "Welcome to class", "is_announcement": true, "updated_at": "2026-01-05T00:00:00Z"},
	})

	// Discussions
	mock.On("GET", "/api/v1/courses/1/discussion_topics", 200, []map[string]any{
		{"id": "500", "title": "Introductions", "message": "Introduce yourself", "is_announcement": false, "updated_at": "2026-02-01T00:00:00Z"},
	})

	// Submissions
	mock.On("GET", "/api/v1/courses/1/students/submissions", 200, []map[string]any{
		{"id": "600", "user_id": "1", "assignment_id": "100", "workflow_state": "graded", "score": 95.0, "updated_at": "2026-03-20T00:00:00Z"},
	})

	// Folders
	mock.On("GET", "/api/v1/courses/1/folders", 200, []map[string]any{
		{"id": "800", "name": "Course Files", "full_name": "course files", "parent_folder_id": nil},
	})

	// Quizzes
	mock.On("GET", "/api/v1/courses/1/quizzes", 200, []map[string]any{
		{"id": "900", "title": "Quiz 1", "points_possible": 50, "published": true, "updated_at": "2026-03-01T00:00:00Z"},
	})

	// Rubrics
	mock.On("GET", "/api/v1/courses/1/rubrics", 200, []map[string]any{
		{"id": "1000", "title": "Essay Rubric", "points_possible": 100},
	})

	// Sections
	mock.On("GET", "/api/v1/courses/1/sections", 200, []map[string]any{
		{"id": "1100", "name": "Section A", "course_id": "1", "total_students": 25},
	})

	// Calendar events
	mock.On("GET", "/api/v1/calendar_events", 200, []map[string]any{
		{"id": "1200", "title": "Midterm", "start_at": "2026-04-01T09:00:00Z", "end_at": "2026-04-01T11:00:00Z", "context_code": "course_1"},
	})

	// Grades (enrollments)
	mock.On("GET", "/api/v1/courses/1/enrollments", 200, []map[string]any{
		{"id": "700", "user_id": "1", "course_id": "1", "type": "StudentEnrollment", "enrollment_state": "active", "grades": map[string]any{"current_score": 92.5, "final_score": 92.5}},
	})
}

func TestExportContext_AllSections(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()
	setupExportMock(mock)

	cfg := &config.ResolvedConfig{
		BaseURL: mock.URL(),
		Token:   "test-token",
		Profile: "default",
	}

	result, err := ExportContext(context.Background(), canvas.NewClient(cfg.BaseURL, cfg.Token, "dev", 0, 0), "1", ExportContextOpts{})
	if err != nil {
		t.Fatalf("ExportContext failed: %v", err)
	}

	// Verify all sections are populated
	if result.Course == nil {
		t.Error("expected course data")
	}
	if len(result.Tabs) != 2 {
		t.Errorf("expected 2 tabs, got %d", len(result.Tabs))
	}
	if len(result.Modules) != 2 {
		t.Errorf("expected 2 modules, got %d", len(result.Modules))
	}
	if len(result.Assignments) != 2 {
		t.Errorf("expected 2 assignments, got %d", len(result.Assignments))
	}
	if len(result.AssignmentGroups) != 1 {
		t.Errorf("expected 1 assignment group, got %d", len(result.AssignmentGroups))
	}
	if len(result.Files) != 2 {
		t.Errorf("expected 2 files, got %d", len(result.Files))
	}
	if len(result.Pages) != 2 {
		t.Errorf("expected 2 pages, got %d", len(result.Pages))
	}
	if len(result.Announcements) != 1 {
		t.Errorf("expected 1 announcement, got %d", len(result.Announcements))
	}
	if len(result.Discussions) != 1 {
		t.Errorf("expected 1 discussion, got %d", len(result.Discussions))
	}
	if len(result.Folders) != 1 {
		t.Errorf("expected 1 folder, got %d", len(result.Folders))
	}
	if len(result.Quizzes) != 1 {
		t.Errorf("expected 1 quiz, got %d", len(result.Quizzes))
	}
	if len(result.Rubrics) != 1 {
		t.Errorf("expected 1 rubric, got %d", len(result.Rubrics))
	}
	if len(result.Sections) != 1 {
		t.Errorf("expected 1 section, got %d", len(result.Sections))
	}
	if len(result.CalendarEvents) != 1 {
		t.Errorf("expected 1 calendar event, got %d", len(result.CalendarEvents))
	}
	if len(result.Submissions) != 1 {
		t.Errorf("expected 1 submission, got %d", len(result.Submissions))
	}
	if len(result.Grades) != 1 {
		t.Errorf("expected 1 grade, got %d", len(result.Grades))
	}

	// Verify _export_meta
	meta := result.ExportMeta
	if len(meta.SectionsSucceeded) != len(meta.SectionsRequested) {
		t.Errorf("expected all sections to succeed: requested=%v succeeded=%v", meta.SectionsRequested, meta.SectionsSucceeded)
	}
	if len(meta.SectionsFailed) != 0 {
		t.Errorf("expected no failed sections, got %v", meta.SectionsFailed)
	}
	if len(meta.Warnings) != 0 {
		t.Errorf("expected no warnings, got %v", meta.Warnings)
	}
	if meta.RequestCount == 0 {
		t.Error("expected request_count > 0")
	}
	if meta.DurationMS == 0 {
		t.Error("expected duration_ms > 0")
	}
}

func TestExportContext_IncludeFlag(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()
	setupExportMock(mock)

	cfg := &config.ResolvedConfig{
		BaseURL: mock.URL(),
		Token:   "test-token",
		Profile: "default",
	}

	result, err := ExportContext(context.Background(), canvas.NewClient(cfg.BaseURL, cfg.Token, "dev", 0, 0), "1", ExportContextOpts{
		Include: []string{"modules", "assignments"},
	})
	if err != nil {
		t.Fatalf("ExportContext failed: %v", err)
	}

	if len(result.Modules) != 2 {
		t.Errorf("expected 2 modules, got %d", len(result.Modules))
	}
	if len(result.Assignments) != 2 {
		t.Errorf("expected 2 assignments, got %d", len(result.Assignments))
	}
	// Sections not requested should be nil
	if result.Tabs != nil {
		t.Errorf("expected tabs to be nil when not requested, got %v", result.Tabs)
	}
	if result.Files != nil {
		t.Errorf("expected files to be nil when not requested, got %v", result.Files)
	}
	if result.Pages != nil {
		t.Errorf("expected pages to be nil when not requested, got %v", result.Pages)
	}

	// Verify meta tracks requested sections
	meta := result.ExportMeta
	if len(meta.SectionsRequested) != 2 {
		t.Errorf("expected 2 sections requested, got %d", len(meta.SectionsRequested))
	}
	if len(meta.SectionsSucceeded) != 2 {
		t.Errorf("expected 2 sections succeeded, got %d", len(meta.SectionsSucceeded))
	}
}

func TestExportContext_JSONFlag(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()
	setupExportMock(mock)

	cfg := &config.ResolvedConfig{
		BaseURL: mock.URL(),
		Token:   "test-token",
		Profile: "default",
	}

	var buf bytes.Buffer
	cmd := newCoursesExportContextCmd()
	cmd.SetContext(WithConfig(context.Background(), cfg))
	cmd.SetOut(&buf)
	_ = cmd.Flags().Set("json", "true")
	_ = cmd.Flags().Set("course", "1")

	err := cmd.RunE(cmd, nil)
	if err != nil {
		t.Fatalf("export-context --json failed: %v", err)
	}

	var env canvas.Envelope
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
		t.Fatalf("failed to parse JSON envelope: %v", err)
	}
	if !env.OK {
		t.Error("expected ok:true in envelope")
	}
	if env.Data == nil {
		t.Fatal("expected data in envelope")
	}
	if env.Meta.Command != "courses.export-context" {
		t.Errorf("expected command 'courses.export-context', got %q", env.Meta.Command)
	}
}

func TestExportContext_OutFlag(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()
	setupExportMock(mock)

	cfg := &config.ResolvedConfig{
		BaseURL: mock.URL(),
		Token:   "test-token",
		Profile: "default",
	}

	tmpDir := t.TempDir()
	outPath := filepath.Join(tmpDir, "export.json")

	var buf bytes.Buffer
	cmd := newCoursesExportContextCmd()
	cmd.SetContext(WithConfig(context.Background(), cfg))
	cmd.SetOut(&buf)
	_ = cmd.Flags().Set("out", outPath)
	_ = cmd.Flags().Set("course", "1")

	err := cmd.RunE(cmd, nil)
	if err != nil {
		t.Fatalf("export-context --out failed: %v", err)
	}

	// Stdout should be empty (file was written instead)
	if buf.Len() != 0 {
		t.Errorf("expected no stdout output, got %d bytes", buf.Len())
	}

	// File should exist and contain valid JSON
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("failed to read output file: %v", err)
	}

	var result ExportResult
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("output file is not valid ExportResult JSON: %v", err)
	}
	if result.ExportMeta.CourseID != "1" {
		t.Errorf("expected course_id '1', got %q", result.ExportMeta.CourseID)
	}
}

func TestExportContext_Section403(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()
	setupExportMock(mock)

	// Override files endpoint to return 403
	mock.On("GET", "/api/v1/courses/1/files", 403, map[string]any{
		"errors": []map[string]any{{"message": "forbidden"}},
	})

	cfg := &config.ResolvedConfig{
		BaseURL: mock.URL(),
		Token:   "test-token",
		Profile: "default",
	}

	result, err := ExportContext(context.Background(), canvas.NewClient(cfg.BaseURL, cfg.Token, "dev", 0, 0), "1", ExportContextOpts{})
	if err != nil {
		t.Fatalf("ExportContext should not return error on 403: %v", err)
	}

	// Files should be nil (section failed)
	if result.Files != nil {
		t.Errorf("expected files to be nil on 403, got %v", result.Files)
	}

	// files should be in failed sections
	found := slices.Contains(result.ExportMeta.SectionsFailed, "files")
	if !found {
		t.Errorf("expected 'files' in sections_failed, got %v", result.ExportMeta.SectionsFailed)
	}

	// Should have a warning
	if len(result.ExportMeta.Warnings) == 0 {
		t.Error("expected warning for 403 failure")
	}

	// Other sections should still succeed
	if result.Modules == nil {
		t.Error("modules should succeed even when files fails")
	}
	if result.Assignments == nil {
		t.Error("assignments should succeed even when files fails")
	}
}

func TestExportContext_Section401(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()
	setupExportMock(mock)

	// Override tabs to return 401 (auth failure)
	mock.On("GET", "/api/v1/courses/1/tabs", 401, map[string]any{
		"errors": []map[string]any{{"message": "unauthorized"}},
	})

	cfg := &config.ResolvedConfig{
		BaseURL: mock.URL(),
		Token:   "test-token",
		Profile: "default",
	}

	_, err := ExportContext(context.Background(), canvas.NewClient(cfg.BaseURL, cfg.Token, "dev", 0, 0), "1", ExportContextOpts{})
	if err == nil {
		t.Fatal("expected error on 401, got nil")
	}
	if !isAuthError(err) {
		t.Errorf("expected auth error, got: %v", err)
	}
}

func TestExportContext_ExportMeta(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()
	setupExportMock(mock)

	cfg := &config.ResolvedConfig{
		BaseURL: mock.URL(),
		Token:   "test-token",
		Profile: "default",
	}

	result, err := ExportContext(context.Background(), canvas.NewClient(cfg.BaseURL, cfg.Token, "dev", 0, 0), "1", ExportContextOpts{
		Include: []string{"modules", "assignments"},
	})
	if err != nil {
		t.Fatalf("ExportContext failed: %v", err)
	}

	meta := result.ExportMeta
	if meta.GeneratedAt == "" {
		t.Error("expected generated_at to be set")
	}
	if meta.CourseID != "1" {
		t.Errorf("expected course_id '1', got %q", meta.CourseID)
	}
	if len(meta.SectionsRequested) != 2 {
		t.Errorf("expected 2 sections requested, got %d", len(meta.SectionsRequested))
	}
	if len(meta.SectionsSucceeded) != 2 {
		t.Errorf("expected 2 sections succeeded, got %d", len(meta.SectionsSucceeded))
	}
	if len(meta.SectionsFailed) != 0 {
		t.Errorf("expected 0 sections failed, got %d", len(meta.SectionsFailed))
	}
	if meta.DurationMS <= 0 {
		t.Errorf("expected duration_ms > 0, got %d", meta.DurationMS)
	}
	if meta.RequestCount <= 0 {
		t.Errorf("expected request_count > 0, got %d", meta.RequestCount)
	}
}

func TestExportContext_SinceFilter(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()
	setupExportMock(mock)

	cfg := &config.ResolvedConfig{
		BaseURL: mock.URL(),
		Token:   "test-token",
		Profile: "default",
	}

	result, err := ExportContext(context.Background(), canvas.NewClient(cfg.BaseURL, cfg.Token, "dev", 0, 0), "1", ExportContextOpts{
		Include: []string{"modules", "assignments", "files", "pages"},
		Since:   "2026-04-01T00:00:00Z",
	})
	if err != nil {
		t.Fatalf("ExportContext failed: %v", err)
	}

	// Modules: only "Week 2" has updated_at=2026-05-01 >= 2026-04-01
	if len(result.Modules) != 1 {
		t.Errorf("expected 1 module after --since filter, got %d", len(result.Modules))
	}
	if len(result.Modules) > 0 {
		mod := mustUnmarshalMap(t, result.Modules[0])
		if mod["name"] != "Week 2" {
			t.Errorf("expected module 'Week 2', got %q", mod["name"])
		}
	}

	// Assignments: only "Essay 2" has updated_at=2026-06-01 >= 2026-04-01
	if len(result.Assignments) != 1 {
		t.Errorf("expected 1 assignment after --since filter, got %d", len(result.Assignments))
	}

	// Files: only "slides.pptx" has updated_at=2026-07-01 >= 2026-04-01
	if len(result.Files) != 1 {
		t.Errorf("expected 1 file after --since filter, got %d", len(result.Files))
	}

	// Pages: only "Schedule" has updated_at=2026-06-01 >= 2026-04-01
	if len(result.Pages) != 1 {
		t.Errorf("expected 1 page after --since filter, got %d", len(result.Pages))
	}
}

// --- fetchPagesFromModules ---

func TestFilterSince_EmptyItems(t *testing.T) {
	since, _ := time.Parse(time.RFC3339, "2026-01-01T00:00:00Z")
	result := filterSince(nil, since)
	if result != nil {
		t.Errorf("expected nil for empty input, got %v", result)
	}
}

func TestFilterSince_ZeroTime(t *testing.T) {
	items := rawItems(t, []any{
		map[string]any{"id": "1", "updated_at": "2026-01-01T00:00:00Z"},
		map[string]any{"id": "2", "updated_at": "2025-01-01T00:00:00Z"},
	})
	result := filterSince(items, time.Time{})
	if len(result) != 2 {
		t.Errorf("expected all items kept with zero time, got %d", len(result))
	}
}

func TestFilterSince_AllFiltered(t *testing.T) {
	since, _ := time.Parse(time.RFC3339, "2026-12-01T00:00:00Z")
	items := rawItems(t, []any{
		map[string]any{"id": "1", "updated_at": "2026-01-01T00:00:00Z"},
		map[string]any{"id": "2", "updated_at": "2026-02-01T00:00:00Z"},
	})
	result := filterSince(items, since)
	if len(result) != 0 {
		t.Errorf("expected all items filtered, got %d", len(result))
	}
}

func TestFilterSince_NoneFiltered(t *testing.T) {
	since, _ := time.Parse(time.RFC3339, "2025-01-01T00:00:00Z")
	items := rawItems(t, []any{
		map[string]any{"id": "1", "updated_at": "2026-06-01T00:00:00Z"},
		map[string]any{"id": "2", "updated_at": "2026-07-01T00:00:00Z"},
	})
	result := filterSince(items, since)
	if len(result) != 2 {
		t.Errorf("expected no items filtered, got %d", len(result))
	}
}

func TestFilterSince_NonMapItems(t *testing.T) {
	since, _ := time.Parse(time.RFC3339, "2026-06-01T00:00:00Z")
	items := rawItems(t, []any{
		"string item",
		42,
		true,
	})
	result := filterSince(items, since)
	if len(result) != 3 {
		t.Errorf("expected all non-map items kept, got %d", len(result))
	}
}

func TestFilterSince_MissingUpdatedAt(t *testing.T) {
	since, _ := time.Parse(time.RFC3339, "2026-06-01T00:00:00Z")
	items := rawItems(t, []any{
		map[string]any{"id": "1", "name": "no date field"},
	})
	result := filterSince(items, since)
	if len(result) != 1 {
		t.Errorf("expected item without updated_at to be kept, got %d", len(result))
	}
}

func TestFilterSince_NonStringUpdatedAt(t *testing.T) {
	since, _ := time.Parse(time.RFC3339, "2026-06-01T00:00:00Z")
	items := rawItems(t, []any{
		map[string]any{"id": "1", "updated_at": 12345},
		map[string]any{"id": "2", "updated_at": true},
		map[string]any{"id": "3", "updated_at": nil},
	})
	result := filterSince(items, since)
	if len(result) != 3 {
		t.Errorf("expected items with non-string updated_at to be kept, got %d", len(result))
	}
}

func TestFilterSince_UnparseableDate(t *testing.T) {
	since, _ := time.Parse(time.RFC3339, "2026-06-01T00:00:00Z")
	items := rawItems(t, []any{
		map[string]any{"id": "1", "updated_at": "not-a-date"},
		map[string]any{"id": "2", "updated_at": "2026/01/01"},
	})
	result := filterSince(items, since)
	if len(result) != 2 {
		t.Errorf("expected items with unparseable dates to be kept, got %d", len(result))
	}
}

func TestFilterSince_ExactBoundary(t *testing.T) {
	since, _ := time.Parse(time.RFC3339, "2026-06-01T00:00:00Z")
	items := rawItems(t, []any{
		map[string]any{"id": "1", "updated_at": "2026-06-01T00:00:00Z"}, // exactly equal
		map[string]any{"id": "2", "updated_at": "2026-05-31T23:59:59Z"}, // 1 second before
	})
	result := filterSince(items, since)
	if len(result) != 1 {
		t.Errorf("expected 1 item at boundary, got %d", len(result))
	}
}

func TestScanJSONValueValidation(t *testing.T) {
	valid := []string{
		`null`, `true`, `false`, `0`, `-0`, `12`, `-12.5e+3`, `"text"`, `"a\u1234"`,
		`[]`, `{}`, `[1,true,null,{"x":[],"y":{}}]`, `{"a":1,"b":[2,3],"c":{"d":"e"}}`,
	}
	for _, input := range valid {
		end, err := scanJSONValue([]byte(input), 0)
		if err != nil || end != len(input) {
			t.Errorf("scanJSONValue(%q) = end %d, err %v; want full valid value", input, end, err)
		}
	}

	prefix := []byte(`{"a":"}"},tail`)
	end, err := scanJSONValue(prefix, 0)
	if err != nil || end != len(`{"a":"}"}`) {
		t.Errorf("scanJSONValue prefix end = %d, err %v; want %d", end, err, len(`{"a":"}"}`))
	}

	invalid := []string{
		`"`, `1.`, `1e`, `-`, `tru`, `abc`, `[1`, `[}]`, `{"a":[}]`,
	}
	for _, input := range invalid {
		if end, err := scanJSONValue([]byte(input), 0); err == nil {
			t.Errorf("scanJSONValue(%q) unexpectedly succeeded at %d", input, end)
		}
	}
}

func TestFilterSince_MalformedItemKept(t *testing.T) {
	since, _ := time.Parse(time.RFC3339, "2026-06-01T00:00:00Z")
	items := []json.RawMessage{
		json.RawMessage(`{"updated_at":"2025-01-01T00:00:00Z","bad":abc}`),
	}
	result := filterSince(items, since)
	if len(result) != 1 {
		t.Errorf("expected malformed item to be kept leniently, got %d", len(result))
	}
}

func TestFilterSince_TopLevelUpdatedAtOnly(t *testing.T) {
	since, _ := time.Parse(time.RFC3339, "2026-06-01T00:00:00Z")
	items := []json.RawMessage{
		json.RawMessage(`{"updated_at":"2025-01-01T00:00:00Z","nested":{"updated_at":"2027-01-01T00:00:00Z"}}`),
	}
	result := filterSince(items, since)
	if len(result) != 0 {
		t.Errorf("expected nested updated_at not to keep an outdated top-level item, got %d", len(result))
	}
}

func TestFilterSince_DuplicateAndEscapedKeys(t *testing.T) {
	since, _ := time.Parse(time.RFC3339, "2026-06-01T00:00:00Z")
	items := []json.RawMessage{
		json.RawMessage(`{"updated_at":"2027-01-01T00:00:00Z","updated_at":"2025-01-01T00:00:00Z"}`),
		json.RawMessage(`{"\u0075pdated_at":"2025-01-01T00:00:00Z"}`),
	}
	result := filterSince(items, since)
	if len(result) != 0 {
		t.Errorf("expected last duplicate and escaped updated_at keys to be honored, got %d", len(result))
	}
}

func TestFilterSince_EncodingJSONKeySemantics(t *testing.T) {
	since, _ := time.Parse(time.RFC3339, "2026-06-01T00:00:00Z")
	items := []json.RawMessage{
		json.RawMessage(`{"id":1,"updated_at":"2025-01-01T00:00:00Z","updated_at":null}`),
		json.RawMessage(`{"id":2,"updated_at":1,"updated_at":"2025-01-01T00:00:00Z"}`),
		json.RawMessage(`{"id":3,"UPDATED_AT":"2025-01-01T00:00:00Z"}`),
		json.RawMessage(`{"id":4,"updated_at":null,"UPDATED_AT":"2027-01-01T00:00:00Z"}`),
	}
	result := filterSince(items, since)
	if len(result) != 2 {
		t.Fatalf("expected type-error and post-cutoff items to remain, got %d: %v", len(result), result)
	}
	if !bytes.Contains(result[0], []byte(`"id":2`)) || !bytes.Contains(result[1], []byte(`"id":4`)) {
		t.Errorf("expected items 2 and 4 to remain, got %v", result)
	}
}

func TestFilterSince_TimezoneOffsetsAndFractions(t *testing.T) {
	since, _ := time.Parse(time.RFC3339, "2026-06-01T12:00:00Z")
	items := []json.RawMessage{
		json.RawMessage(`{"id":1,"updated_at":"2026-06-01T13:00:00+02:00"}`),
		json.RawMessage(`{"id":2,"updated_at":"2026-06-01T11:59:59.999999999Z"}`),
		json.RawMessage(`{"id":3,"updated_at":"2026-06-01T13:00:00+00:30"}`),
	}
	result := filterSince(items, since)
	if len(result) != 1 {
		t.Fatalf("expected only the post-boundary offset timestamp, got %d", len(result))
	}
	if !bytes.Contains(result[0], []byte(`"id":3`)) {
		t.Errorf("expected item 3 to remain, got %s", result[0])
	}
}

func TestInjectModuleItemsSplicesRawJSON(t *testing.T) {
	module := json.RawMessage(`{"id":10,"score":1.0,"meta":{"nested":[true,{"x":"}"}]},"items":null,"name":"Week 1"}`)
	items := []json.RawMessage{json.RawMessage(`{"id":100,"label":"raw"}`)}
	got := injectModuleItems(module, items)
	want := `{"id":10,"score":1.0,"meta":{"nested":[true,{"x":"}"}]},"items":[{"id":100,"label":"raw"}],"name":"Week 1"}`
	if string(got) != want {
		t.Errorf("unexpected spliced module:\n got %s\nwant %s", got, want)
	}
	if !json.Valid(got) {
		t.Error("spliced module is not valid JSON")
	}
}

func TestInjectModuleItemsAppendsItemsAndPreservesEscapedKeys(t *testing.T) {
	module := json.RawMessage(`{"na\u006de":"Week","id":10}`)
	got := injectModuleItems(module, []json.RawMessage{})
	want := `{"na\u006de":"Week","id":10,"items":[]}`
	if string(got) != want {
		t.Errorf("unexpected spliced module: got %s, want %s", got, want)
	}
}

func TestInjectModuleItemsInvalidObjectReturnsOriginal(t *testing.T) {
	module := json.RawMessage(`{"id":`)
	got := injectModuleItems(module, []json.RawMessage{json.RawMessage(`{"id":1}`)})
	if string(got) != string(module) {
		t.Errorf("expected invalid module to be returned unchanged, got %s", got)
	}
}

// --- classifyError ---

// --- classifyStatusCode ---

// --- isAuthError ---

// --- exportExitCode ---

// --- fetchListRaw error paths ---

func TestFetchListRaw_NilQuerySetsDefault(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/test", 200, []map[string]any{{"id": "1"}})

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	items, reqCount, err := fetchListRaw(context.Background(), client, "/api/v1/test", nil, 50, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reqCount != 1 {
		t.Errorf("expected 1 request, got %d", reqCount)
	}
	if len(items) != 1 {
		t.Errorf("expected 1 item, got %d", len(items))
	}
	last := mock.LastRequest()
	if last.Query.Get("per_page") != "50" {
		t.Errorf("expected per_page=50, got %q", last.Query.Get("per_page"))
	}
}

func TestFetchListRaw_PageSizeZero(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/test", 200, []map[string]any{{"id": "1"}})

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	_, _, err := fetchListRaw(context.Background(), client, "/api/v1/test", nil, 0, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	last := mock.LastRequest()
	if last.Query.Get("per_page") != "" {
		t.Errorf("expected no per_page for pageSize=0, got %q", last.Query.Get("per_page"))
	}
}

func TestFetchListRaw_CancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	mock := testutil.NewMockCanvas()
	defer mock.Close()

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	_, _, err := fetchListRaw(ctx, client, "/api/v1/test", nil, 100, nil)
	if err == nil {
		t.Fatal("expected error for canceled context, got nil")
	}
}

// --- fetchSingleRaw error paths ---

// --- ExportContext edge cases ---

// --- fetchCourseSection error path ---

func TestNewCoursesExportContextCmd_InvalidSinceFlag(t *testing.T) {
	cfg := &config.ResolvedConfig{
		BaseURL: "http://localhost",
		Token:   "test-token",
		Profile: "default",
	}

	var buf bytes.Buffer
	cmd := newCoursesExportContextCmd()
	cmd.SetContext(WithConfig(context.Background(), cfg))
	cmd.SetOut(&buf)
	_ = cmd.Flags().Set("course", "1")
	_ = cmd.Flags().Set("since", "bad-date")

	err := cmd.RunE(cmd, nil)
	if err == nil {
		t.Fatal("expected error for invalid --since, got nil")
	}
	if !strings.Contains(err.Error(), "invalid --since value") {
		t.Errorf("expected 'invalid --since value' in error, got %q", err.Error())
	}
}

func TestNewCoursesExportContextCmd_AuthErrorJSONMode(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1", 401, map[string]any{
		"errors": []map[string]any{{"message": "unauthorized"}},
	})

	cfg := &config.ResolvedConfig{
		BaseURL: mock.URL(),
		Token:   "test-token",
		Profile: "default",
	}

	var buf bytes.Buffer
	cmd := newCoursesExportContextCmd()
	cmd.SetContext(WithConfig(context.Background(), cfg))
	cmd.SetOut(&buf)
	_ = cmd.Flags().Set("json", "true")
	_ = cmd.Flags().Set("course", "1")
	_ = cmd.Flags().Set("include", "course")

	err := cmd.RunE(cmd, nil)
	if err != nil {
		t.Fatalf("unexpected error (auth error should be written to JSON, not returned): %v", err)
	}

	var env canvas.Envelope
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
		t.Fatalf("failed to parse JSON envelope: %v", err)
	}
	if env.OK {
		t.Error("expected ok:false for auth error envelope")
	}
}

func TestNewCoursesExportContextCmd_AuthErrorNonJSON(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1", 401, map[string]any{
		"errors": []map[string]any{{"message": "unauthorized"}},
	})

	cfg := &config.ResolvedConfig{
		BaseURL: mock.URL(),
		Token:   "test-token",
		Profile: "default",
	}

	var buf bytes.Buffer
	cmd := newCoursesExportContextCmd()
	cmd.SetContext(WithConfig(context.Background(), cfg))
	cmd.SetOut(&buf)
	_ = cmd.Flags().Set("course", "1")
	_ = cmd.Flags().Set("include", "course")

	err := cmd.RunE(cmd, nil)
	if err == nil {
		t.Fatal("expected error for auth failure in non-JSON mode, got nil")
	}
	if !isAuthError(err) {
		t.Errorf("expected authError, got %T: %v", err, err)
	}
}

func TestNewCoursesExportContextCmd_RawJSONMode(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()
	setupExportMock(mock)

	cfg := &config.ResolvedConfig{
		BaseURL: mock.URL(),
		Token:   "test-token",
		Profile: "default",
	}

	var buf bytes.Buffer
	cmd := newCoursesExportContextCmd()
	cmd.SetContext(WithConfig(context.Background(), cfg))
	cmd.SetOut(&buf)
	_ = cmd.Flags().Set("course", "1")
	_ = cmd.Flags().Set("include", "course")

	err := cmd.RunE(cmd, nil)
	if err != nil {
		t.Fatalf("export-context raw JSON mode failed: %v", err)
	}

	var result ExportResult
	if err := json.Unmarshal(buf.Bytes(), &result); err != nil {
		t.Fatalf("failed to parse raw JSON: %v", err)
	}
	if result.ExportMeta.CourseID != "1" {
		t.Errorf("expected course_id '1', got %q", result.ExportMeta.CourseID)
	}
}

func TestNewCoursesExportContextCmd_IncludeFlag(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()
	setupExportMock(mock)

	cfg := &config.ResolvedConfig{
		BaseURL: mock.URL(),
		Token:   "test-token",
		Profile: "default",
	}

	var buf bytes.Buffer
	cmd := newCoursesExportContextCmd()
	cmd.SetContext(WithConfig(context.Background(), cfg))
	cmd.SetOut(&buf)
	_ = cmd.Flags().Set("course", "1")
	_ = cmd.Flags().Set("include", "course,modules")

	err := cmd.RunE(cmd, nil)
	if err != nil {
		t.Fatalf("export-context --include failed: %v", err)
	}

	var result ExportResult
	if err := json.Unmarshal(buf.Bytes(), &result); err != nil {
		t.Fatalf("failed to parse JSON: %v", err)
	}
	if len(result.ExportMeta.SectionsRequested) != 2 {
		t.Errorf("expected 2 sections requested, got %d", len(result.ExportMeta.SectionsRequested))
	}
}

func TestNewCoursesExportContextCmd_SinceFlag(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()
	setupExportMock(mock)

	cfg := &config.ResolvedConfig{
		BaseURL: mock.URL(),
		Token:   "test-token",
		Profile: "default",
	}

	var buf bytes.Buffer
	cmd := newCoursesExportContextCmd()
	cmd.SetContext(WithConfig(context.Background(), cfg))
	cmd.SetOut(&buf)
	_ = cmd.Flags().Set("course", "1")
	_ = cmd.Flags().Set("include", "assignments")
	_ = cmd.Flags().Set("since", "2026-06-01T00:00:00Z")

	err := cmd.RunE(cmd, nil)
	if err != nil {
		t.Fatalf("export-context --since failed: %v", err)
	}

	var result ExportResult
	if err := json.Unmarshal(buf.Bytes(), &result); err != nil {
		t.Fatalf("failed to parse JSON: %v", err)
	}
	if len(result.Assignments) != 1 {
		t.Errorf("expected 1 assignment after --since filter, got %d", len(result.Assignments))
	}
}

// --- fetchListRaw pagination ---

func TestFetchListRaw_Pagination(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.SetPagination("/api/v1/test", [][]map[string]any{
		{{"id": "1", "name": "Item 1"}},
		{{"id": "2", "name": "Item 2"}},
		{{"id": "3", "name": "Item 3"}},
	})

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	items, reqCount, err := fetchListRaw(context.Background(), client, "/api/v1/test", nil, 10, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reqCount != 3 {
		t.Errorf("expected 3 requests (3 pages), got %d", reqCount)
	}
	if len(items) != 3 {
		t.Errorf("expected 3 items total, got %d", len(items))
	}
}

func TestFetchListRaw_PaginationWithQuery(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.SetPagination("/api/v1/test", [][]map[string]any{
		{{"id": "1"}},
		{{"id": "2"}},
	})

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	query := url.Values{"filter": {"active"}}
	items, reqCount, err := fetchListRaw(context.Background(), client, "/api/v1/test", query, 10, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reqCount != 2 {
		t.Errorf("expected 2 requests, got %d", reqCount)
	}
	if len(items) != 2 {
		t.Errorf("expected 2 items, got %d", len(items))
	}
}

func TestFetchListRaw_NumberedPaginationPreservesOrder(t *testing.T) {
	srv := newNumberedPagesServer(t, "/api/v1/test", 5, 3)
	defer srv.Close()

	client := canvas.NewClient(srv.URL, "tok", "dev", 0, 0)
	items, reqCount, err := fetchListRaw(context.Background(), client, "/api/v1/test", nil, 3, make(chan struct{}, 2))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reqCount != 5 {
		t.Errorf("expected 5 requests, got %d", reqCount)
	}
	if len(items) != 15 {
		t.Fatalf("expected 15 items, got %d", len(items))
	}
	for i, raw := range items {
		var item struct {
			ID int `json:"id"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			t.Fatalf("item %d is invalid: %v", i, err)
		}
		if item.ID != i+1 {
			t.Fatalf("expected item ID %d at index %d, got %d", i+1, i, item.ID)
		}
	}
}

func TestFetchListRaw_RelativeNumberedPagination(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := 1
		if rawPage := r.URL.Query().Get("page"); rawPage != "" {
			page, _ = strconv.Atoi(rawPage)
		}
		if page == 1 {
			w.Header().Set("Link", `</api/v1/test?page=2>; rel="next", </api/v1/test?page=3>; rel="last"`)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `[{"id":%d}]`, page)
	}))
	defer srv.Close()

	client := canvas.NewClient(srv.URL, "tok", "dev", 0, 0)
	items, reqCount, err := fetchListRaw(context.Background(), client, "/api/v1/test", nil, 1, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reqCount != 3 || len(items) != 3 {
		t.Errorf("expected 3 requests and 3 items, got %d requests and %d items", reqCount, len(items))
	}
}

func TestFetchListRaw_NumberedPaginationStopsAtFirstOrderedError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := 1
		if rawPage := r.URL.Query().Get("page"); rawPage != "" {
			page, _ = strconv.Atoi(rawPage)
		}
		if page == 1 {
			base := "http://" + r.Host + "/api/v1/test"
			w.Header().Set("Link", fmt.Sprintf(`<%s?page=2>; rel="next", <%s?page=4>; rel="last"`, base, base))
		}
		if page == 2 {
			time.Sleep(50 * time.Millisecond)
		}
		if page == 3 {
			http.Error(w, "server error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `[{"id":%d}]`, page)
	}))
	defer srv.Close()

	client := canvas.NewClient(srv.URL, "tok", "dev", 0, 0)
	items, reqCount, err := fetchListRaw(context.Background(), client, "/api/v1/test", nil, 1, make(chan struct{}, 2))
	if err == nil {
		t.Fatal("expected page 3 error, got nil")
	}
	if !strings.Contains(err.Error(), "status 500") {
		t.Errorf("expected first ordered error to be status 500, got %v", err)
	}
	if len(items) != 2 {
		t.Errorf("expected items before the ordered error, got %d", len(items))
	}
	if reqCount != 3 {
		t.Errorf("expected only pages 1-3 to be consumed, got %d requests", reqCount)
	}
}

// --- fetchSingleRaw network error ---

// --- fetchListRaw pagination edge cases ---

func TestFetchListRaw_NextURLNoQuery(t *testing.T) {
	// Custom server that returns a Link header with a next URL without query params
	var baseURL string
	var callCount int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		w.Header().Set("Content-Type", "application/json")
		if callCount == 1 {
			// Page 1: return data with a next link that has no query params
			nextURL := baseURL + "/api/v1/test/page2"
			w.Header().Set("Link", fmt.Sprintf(`<%s>; rel="next"`, nextURL))
			w.WriteHeader(200)
			fmt.Fprint(w, `[{"id":"1"}]`)
		} else {
			// Page 2: return data without Link header
			w.WriteHeader(200)
			fmt.Fprint(w, `[{"id":"2"}]`)
		}
	}))
	defer srv.Close()
	baseURL = srv.URL

	client := canvas.NewClient(srv.URL, "tok", "dev", 0, 0)
	items, reqCount, err := fetchListRaw(context.Background(), client, "/api/v1/test", nil, 10, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reqCount != 2 {
		t.Errorf("expected 2 requests, got %d", reqCount)
	}
	if len(items) != 2 {
		t.Errorf("expected 2 items, got %d", len(items))
	}
}

func TestFetchListRaw_NextURLEmpty(t *testing.T) {
	// Custom server that returns a Link header with "next" but empty URL
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Link", `<>; rel="next"`)
		w.WriteHeader(200)
		fmt.Fprint(w, `[{"id":"1"}]`)
	}))
	defer srv.Close()

	client := canvas.NewClient(srv.URL, "tok", "dev", 0, 0)
	items, reqCount, err := fetchListRaw(context.Background(), client, "/api/v1/test", nil, 10, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if reqCount != 1 {
		t.Errorf("expected 1 request (empty next URL breaks), got %d", reqCount)
	}
	if len(items) != 1 {
		t.Errorf("expected 1 item, got %d", len(items))
	}
}

func TestExportContext_NetworkError(t *testing.T) {
	// Use a closed server to simulate network errors
	closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closed.Close()
	cfg := &config.ResolvedConfig{
		BaseURL: closed.URL,
		Token:   "test-token",
		Profile: "default",
	}

	result, err := ExportContext(context.Background(), canvas.NewClient(cfg.BaseURL, cfg.Token, "dev", 0, 0), "1", ExportContextOpts{
		Include: []string{"modules"}, // just one section to keep test fast
	})
	// Network errors should not return a fatal error; they warn
	if err != nil {
		t.Fatalf("ExportContext should not fail on network error (should warn): %v", err)
	}

	if len(result.ExportMeta.SectionsFailed) == 0 {
		t.Error("expected section to fail on network error")
	}

	if len(result.ExportMeta.Warnings) == 0 {
		t.Error("expected warning for network error")
	}
}

func TestExportContext_ExitCode(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()
	setupExportMock(mock)

	cfg := &config.ResolvedConfig{
		BaseURL: mock.URL(),
		Token:   "test-token",
		Profile: "default",
	}

	// All succeed -> exit 0
	result, err := ExportContext(context.Background(), canvas.NewClient(cfg.BaseURL, cfg.Token, "dev", 0, 0), "1", ExportContextOpts{
		Include: []string{"modules"},
	})
	if err != nil {
		t.Fatalf("ExportContext failed: %v", err)
	}
	code := exportExitCode(result)
	if code != 0 {
		t.Errorf("expected exit code 0 when all succeed, got %d", code)
	}

	// Some failed -> exit 8
	mock.On("GET", "/api/v1/courses/1/files", 403, map[string]any{
		"errors": []map[string]any{{"message": "forbidden"}},
	})
	result2, err := ExportContext(context.Background(), canvas.NewClient(cfg.BaseURL, cfg.Token, "dev", 0, 0), "1", ExportContextOpts{
		Include: []string{"modules", "files"},
	})
	if err != nil {
		t.Fatalf("ExportContext failed: %v", err)
	}
	code2 := exportExitCode(result2)
	if code2 != 8 {
		t.Errorf("expected exit code 8 on partial failure, got %d", code2)
	}
}

func TestFetchListRaw_StatusError(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/test", 500, map[string]any{
		"errors": []map[string]any{{"message": "internal error"}},
	})

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	_, reqCount, err := fetchListRaw(context.Background(), client, "/api/v1/test", nil, 100, nil)
	if err == nil {
		t.Fatal("expected error for 500 status, got nil")
	}
	if reqCount != 1 {
		t.Errorf("expected 1 request, got %d", reqCount)
	}
}

func TestFetchListRaw_401AuthError(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/test", 401, map[string]any{
		"errors": []map[string]any{{"message": "unauthorized"}},
	})

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	_, _, err := fetchListRaw(context.Background(), client, "/api/v1/test", nil, 100, nil)
	if err == nil {
		t.Fatal("expected error for 401 status, got nil")
	}
	if !isAuthError(err) {
		t.Errorf("expected authError, got %T: %v", err, err)
	}
}

func TestFetchListRaw_DecodeError(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/test", 200, "not valid json{{{")

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	_, reqCount, err := fetchListRaw(context.Background(), client, "/api/v1/test", nil, 100, nil)
	if err == nil {
		t.Fatal("expected decode error, got nil")
	}
	if !strings.Contains(err.Error(), "decode list response") {
		t.Errorf("expected 'decode list response' in error, got %q", err.Error())
	}
	if reqCount != 1 {
		t.Errorf("expected 1 request, got %d", reqCount)
	}
}

func TestFetchSingleRaw_StatusError(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/test", 500, map[string]any{
		"errors": []map[string]any{{"message": "internal error"}},
	})

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	_, reqCount, err := fetchSingleRaw(context.Background(), client, "/api/v1/test", nil, nil)
	if err == nil {
		t.Fatal("expected error for 500 status, got nil")
	}
	if reqCount != 1 {
		t.Errorf("expected 1 request, got %d", reqCount)
	}
}

func TestFetchSingleRaw_401AuthError(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/test", 401, map[string]any{
		"errors": []map[string]any{{"message": "unauthorized"}},
	})

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	_, _, err := fetchSingleRaw(context.Background(), client, "/api/v1/test", nil, nil)
	if err == nil {
		t.Fatal("expected error for 401 status, got nil")
	}
	if !isAuthError(err) {
		t.Errorf("expected authError, got %T: %v", err, err)
	}
}

func TestFetchSingleRaw_DecodeError(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/test", 200, "not valid json{{{")

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	_, reqCount, err := fetchSingleRaw(context.Background(), client, "/api/v1/test", nil, nil)
	if err == nil {
		t.Fatal("expected decode error, got nil")
	}
	if !strings.Contains(err.Error(), "decode response") {
		t.Errorf("expected 'decode response' in error, got %q", err.Error())
	}
	if reqCount != 1 {
		t.Errorf("expected 1 request, got %d", reqCount)
	}
}

func TestFetchSingleRaw_NetworkError(t *testing.T) {
	closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closed.Close()
	client := canvas.NewClient(closed.URL, "tok", "dev", 0, 0)
	_, reqCount, err := fetchSingleRaw(context.Background(), client, "/api/v1/test", nil, nil)
	if err == nil {
		t.Fatal("expected network error, got nil")
	}
	// reqCount should still be 1 (the attempt was made)
	if reqCount != 1 {
		t.Errorf("expected 1 request, got %d", reqCount)
	}
}

func TestNewCoursesExportContextCmd_OutFileCreationError(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()
	setupExportMock(mock)

	cfg := &config.ResolvedConfig{
		BaseURL: mock.URL(),
		Token:   "test-token",
		Profile: "default",
	}

	var buf bytes.Buffer
	cmd := newCoursesExportContextCmd()
	cmd.SetContext(WithConfig(context.Background(), cfg))
	cmd.SetOut(&buf)
	_ = cmd.Flags().Set("course", "1")
	_ = cmd.Flags().Set("include", "course")
	_ = cmd.Flags().Set("out", "/nonexistent/dir/export.json")

	err := cmd.RunE(cmd, nil)
	if err == nil {
		t.Fatal("expected error for bad --out path, got nil")
	}
	if !strings.Contains(err.Error(), "create output file") {
		t.Errorf("expected 'create output file' in error, got %q", err.Error())
	}
}

// --- rewritten tests for the declarative/concurrent implementation ---

func newModuleTestState() *exportState {
	return &exportState{sem: make(chan struct{}, 4), modulesDone: make(chan struct{})}
}

func newPagesTestState(t *testing.T, modules []any) *exportState {
	t.Helper()
	done := make(chan struct{})
	close(done)
	return &exportState{sem: make(chan struct{}, 4), modulesDone: done, modules: rawItems(t, modules)}
}

func TestFetchCourseSection_401(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1", 401, map[string]any{
		"errors": []map[string]any{{"message": "unauthorized"}},
	})

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	state := newModuleTestState()
	slot := &sectionSlot{}

	err := fetchCourseSection(context.Background(), client, "1", state, slot)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !isAuthError(err) {
		t.Errorf("expected authError, got %T: %v", err, err)
	}
}

func TestFetchModulesSection_WithItemsAlreadyPopulated(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1/modules", 200, []map[string]any{
		{
			"id":   10.0,
			"name": "Week 1",
			"items": []any{
				map[string]any{"id": "100", "title": "Item 1"},
			},
		},
	})

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	state := newModuleTestState()
	slot := &sectionSlot{}

	err := fetchModulesSection(context.Background(), client, "1", time.Time{}, state, slot)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if state.reqCount.Load() != 1 {
		t.Errorf("expected 1 request (items already populated), got %d", state.reqCount.Load())
	}
	if len(slot.items) != 1 {
		t.Errorf("expected 1 module, got %d", len(slot.items))
	}
}

func TestFetchModulesSection_FetchItemsSuccess(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1/modules", 200, []map[string]any{
		{"id": 10.0, "name": "Week 1", "items_count": 3.0},
	})
	mock.On("GET", "/api/v1/courses/1/modules/10/items", 200, []map[string]any{
		{"id": "100", "title": "Item 1", "type": "Page"},
		{"id": "101", "title": "Item 2", "type": "Assignment"},
	})

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	state := newModuleTestState()
	slot := &sectionSlot{}

	err := fetchModulesSection(context.Background(), client, "1", time.Time{}, state, slot)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if state.reqCount.Load() != 2 {
		t.Errorf("expected 2 requests, got %d", state.reqCount.Load())
	}
	if len(slot.items) != 1 {
		t.Fatalf("expected 1 module, got %d", len(slot.items))
	}
	mod := mustUnmarshalMap(t, slot.items[0])
	items, ok := mod["items"].([]any)
	if !ok {
		t.Fatal("module items is not a slice")
	}
	if len(items) != 2 {
		t.Errorf("expected 2 items, got %d", len(items))
	}
}

func TestFetchModulesSection_StringIDSkipsItemFetch(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1/modules", 200, []map[string]any{
		{"id": "10", "name": "Week 1", "items_count": 3},
	})

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	state := newModuleTestState()
	slot := &sectionSlot{}

	err := fetchModulesSection(context.Background(), client, "1", time.Time{}, state, slot)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if state.reqCount.Load() != 1 {
		t.Errorf("expected 1 request (string id skips fetch), got %d", state.reqCount.Load())
	}
}

func TestFetchModulesSection_WhitespaceEmptyItemsArray(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	// A whitespace-padded empty items array is still empty: fan out for items.
	mock.On("GET", "/api/v1/courses/1/modules", 200, `[{"id":10,"name":"Week 1","items_count":3,"items":[ ]}]`)
	mock.On("GET", "/api/v1/courses/1/modules/10/items", 200, []map[string]any{
		{"id": "100", "title": "Item 1"},
	})

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	state := newModuleTestState()
	slot := &sectionSlot{}

	err := fetchModulesSection(context.Background(), client, "1", time.Time{}, state, slot)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if state.reqCount.Load() != 2 {
		t.Errorf("expected 2 requests (empty items array fans out), got %d", state.reqCount.Load())
	}
}

func TestFetchModulesSection_ZeroItemsCount(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1/modules", 200, []map[string]any{
		{"id": 10.0, "name": "Week 1", "items_count": 0.0},
	})

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	state := newModuleTestState()
	slot := &sectionSlot{}

	err := fetchModulesSection(context.Background(), client, "1", time.Time{}, state, slot)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if state.reqCount.Load() != 1 {
		t.Errorf("expected 1 request (items_count=0 skips fetch), got %d", state.reqCount.Load())
	}
}

func TestFetchModulesSection_NoItemsCount(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1/modules", 200, []map[string]any{
		{"id": 10.0, "name": "Week 1"},
	})

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	state := newModuleTestState()
	slot := &sectionSlot{}

	err := fetchModulesSection(context.Background(), client, "1", time.Time{}, state, slot)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if state.reqCount.Load() != 1 {
		t.Errorf("expected 1 request (no items_count skips fetch), got %d", state.reqCount.Load())
	}
}

func TestFetchPagesSection_PageWithoutURL(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1/pages", 200, []map[string]any{
		{"title": "No URL Page", "published": true},
	})

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	state := newPagesTestState(t, nil)
	slot := &sectionSlot{}

	err := fetchPagesSection(context.Background(), client, "1", time.Time{}, state, slot)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if state.reqCount.Load() != 1 {
		t.Errorf("expected 1 request, got %d", state.reqCount.Load())
	}
	if len(slot.items) != 1 {
		t.Errorf("expected 1 page (without URL), got %d", len(slot.items))
	}
}

func moduleWithPageItems(items ...any) []any {
	return []any{
		map[string]any{"id": "10", "name": "Week 1", "items": items},
	}
}

func TestFetchPagesFromModules_ExtractsPageURLs(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1/pages/syllabus", 200, map[string]any{
		"url": "syllabus", "title": "Syllabus", "body": "<p>Full syllabus</p>",
		"published": true, "created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-10T00:00:00Z",
	})
	mock.On("GET", "/api/v1/courses/1/pages/schedule", 200, map[string]any{
		"url": "schedule", "title": "Schedule", "body": "<p>Weekly schedule</p>",
		"published": true, "created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-06-01T00:00:00Z",
	})

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	modules := moduleWithPageItems(
		map[string]any{"type": "Page", "page_url": "syllabus", "title": "Syllabus"},
		map[string]any{"type": "Page", "page_url": "schedule", "title": "Schedule"},
	)
	state := newPagesTestState(t, modules)
	slot := &sectionSlot{}

	err := fetchPagesFromModules(context.Background(), client, "1", time.Time{}, state, slot)
	if err != nil {
		t.Fatalf("fetchPagesFromModules failed: %v", err)
	}
	if state.reqCount.Load() != 2 {
		t.Errorf("expected 2 requests, got %d", state.reqCount.Load())
	}
	if len(slot.items) != 2 {
		t.Errorf("expected 2 pages, got %d", len(slot.items))
	}
}

func TestFetchPagesFromModules_SkipsNonPageItems(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1/pages/syllabus", 200, map[string]any{
		"url": "syllabus", "title": "Syllabus", "body": "<p>Full syllabus</p>",
		"published": true, "created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-10T00:00:00Z",
	})

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	modules := moduleWithPageItems(
		map[string]any{"type": "Page", "page_url": "syllabus", "title": "Syllabus"},
		map[string]any{"type": "Assignment", "title": "Essay 1"},
		map[string]any{"type": "Quiz", "title": "Quiz 1"},
	)
	state := newPagesTestState(t, modules)
	slot := &sectionSlot{}

	err := fetchPagesFromModules(context.Background(), client, "1", time.Time{}, state, slot)
	if err != nil {
		t.Fatalf("fetchPagesFromModules failed: %v", err)
	}
	if state.reqCount.Load() != 1 {
		t.Errorf("expected 1 request (only Page items), got %d", state.reqCount.Load())
	}
	if len(slot.items) != 1 {
		t.Errorf("expected 1 page, got %d", len(slot.items))
	}
}

func TestFetchPagesFromModules_DeduplicatesPageURLs(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1/pages/syllabus", 200, map[string]any{
		"url": "syllabus", "title": "Syllabus", "body": "<p>Full syllabus</p>",
		"published": true, "created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-10T00:00:00Z",
	})

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	modules := []any{
		map[string]any{"id": "10", "name": "Week 1", "items": []any{
			map[string]any{"type": "Page", "page_url": "syllabus", "title": "Syllabus"},
		}},
		map[string]any{"id": "11", "name": "Week 2", "items": []any{
			map[string]any{"type": "Page", "page_url": "syllabus", "title": "Syllabus Again"},
		}},
	}
	state := newPagesTestState(t, modules)
	slot := &sectionSlot{}

	err := fetchPagesFromModules(context.Background(), client, "1", time.Time{}, state, slot)
	if err != nil {
		t.Fatalf("fetchPagesFromModules failed: %v", err)
	}
	if state.reqCount.Load() != 1 {
		t.Errorf("expected 1 request (duplicate skipped), got %d", state.reqCount.Load())
	}
}

func TestFetchPagesFromModules_FetchErrorIncludesStub(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1/pages/forbidden", 403, map[string]any{
		"errors": []map[string]any{{"message": "forbidden"}},
	})

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	modules := moduleWithPageItems(
		map[string]any{"type": "Page", "page_url": "forbidden", "title": "Forbidden Page"},
	)
	state := newPagesTestState(t, modules)
	slot := &sectionSlot{}

	err := fetchPagesFromModules(context.Background(), client, "1", time.Time{}, state, slot)
	if err != nil {
		t.Fatalf("fetchPagesFromModules should not return error on fetch failure: %v", err)
	}
	if state.reqCount.Load() != 1 {
		t.Errorf("expected 1 request, got %d", state.reqCount.Load())
	}
	if len(slot.items) != 1 {
		t.Errorf("expected 1 page (stub), got %d", len(slot.items))
	}
}

func TestFetchPagesFromModules_EmptyModules(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	state := newPagesTestState(t, []any{})
	slot := &sectionSlot{}

	err := fetchPagesFromModules(context.Background(), client, "1", time.Time{}, state, slot)
	if err != nil {
		t.Fatalf("fetchPagesFromModules failed: %v", err)
	}
	if state.reqCount.Load() != 0 {
		t.Errorf("expected 0 requests, got %d", state.reqCount.Load())
	}
	if len(slot.items) != 0 {
		t.Errorf("expected no pages for empty modules, got %v", slot.items)
	}
}

func TestFetchPagesFromModules_SkipsEmptyPageURL(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	modules := moduleWithPageItems(
		map[string]any{"type": "Page", "page_url": "", "title": "Empty URL Page"},
	)
	state := newPagesTestState(t, modules)
	slot := &sectionSlot{}

	err := fetchPagesFromModules(context.Background(), client, "1", time.Time{}, state, slot)
	if err != nil {
		t.Fatalf("fetchPagesFromModules failed: %v", err)
	}
	if state.reqCount.Load() != 0 {
		t.Errorf("expected 0 requests (empty page_url skipped), got %d", state.reqCount.Load())
	}
}

func TestFetchPagesFromModules_InvalidModuleType(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	modules := []any{
		"not a map",
		42,
		map[string]any{"id": "10", "name": "Empty Module"},
		map[string]any{"id": "11", "name": "Bad Items", "items": "not an array"},
	}
	state := newPagesTestState(t, modules)
	slot := &sectionSlot{}

	err := fetchPagesFromModules(context.Background(), client, "1", time.Time{}, state, slot)
	if err != nil {
		t.Fatalf("fetchPagesFromModules failed: %v", err)
	}
	if state.reqCount.Load() != 0 {
		t.Errorf("expected 0 requests (invalid modules skipped), got %d", state.reqCount.Load())
	}
}

func TestFetchPagesFromModules_InvalidItemType(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1/pages/valid-page", 200, map[string]any{
		"url": "valid-page", "title": "Valid Page", "body": "<p>Content</p>",
		"published": true, "created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-10T00:00:00Z",
	})

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	modules := moduleWithPageItems(
		"not a map",
		42,
		map[string]any{"type": "Page", "page_url": "valid-page", "title": "Valid Page"},
	)
	state := newPagesTestState(t, modules)
	slot := &sectionSlot{}

	err := fetchPagesFromModules(context.Background(), client, "1", time.Time{}, state, slot)
	if err != nil {
		t.Fatalf("fetchPagesFromModules failed: %v", err)
	}
	if state.reqCount.Load() != 1 {
		t.Errorf("expected 1 request (invalid items skipped), got %d", state.reqCount.Load())
	}
	if len(slot.items) != 1 {
		t.Errorf("expected 1 page, got %d", len(slot.items))
	}
}

func TestFetchPagesFromModules_SinceFilter(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()

	mock.On("GET", "/api/v1/courses/1/pages/old-page", 200, map[string]any{
		"url": "old-page", "title": "Old Page", "body": "<p>Old</p>",
		"published": true, "created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-10T00:00:00Z",
	})
	mock.On("GET", "/api/v1/courses/1/pages/new-page", 200, map[string]any{
		"url": "new-page", "title": "New Page", "body": "<p>New</p>",
		"published": true, "created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-06-10T00:00:00Z",
	})

	client := canvas.NewClient(mock.URL(), "tok", "dev", 0, 0)
	modules := moduleWithPageItems(
		map[string]any{"type": "Page", "page_url": "old-page", "title": "Old Page"},
		map[string]any{"type": "Page", "page_url": "new-page", "title": "New Page"},
	)
	state := newPagesTestState(t, modules)
	slot := &sectionSlot{}

	since, _ := time.Parse(time.RFC3339, "2026-04-01T00:00:00Z")
	err := fetchPagesFromModules(context.Background(), client, "1", since, state, slot)
	if err != nil {
		t.Fatalf("fetchPagesFromModules failed: %v", err)
	}
	if len(slot.items) != 1 {
		t.Fatalf("expected 1 page after since filter, got %d", len(slot.items))
	}
	page := mustUnmarshalMap(t, slot.items[0])
	if page["url"] != "new-page" {
		t.Errorf("expected new-page, got %v", page["url"])
	}
}

// --- concurrency ---

func TestClampConcurrency(t *testing.T) {
	cases := map[int]int{0: 4, -1: 4, 1: 1, 4: 4, 8: 8, 9: 8, 100: 8}
	for in, want := range cases {
		if got := clampConcurrency(in); got != want {
			t.Errorf("clampConcurrency(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestExportContext_ConcurrentMatchesSequential(t *testing.T) {
	run := func(concurrency int) *ExportResult {
		mock := testutil.NewMockCanvas()
		defer mock.Close()
		setupExportMock(mock)
		cfg := &config.ResolvedConfig{BaseURL: mock.URL(), Token: "test-token", Profile: "default"}
		result, err := ExportContext(context.Background(), canvas.NewClient(cfg.BaseURL, cfg.Token, "dev", 0, 0), "1", ExportContextOpts{Concurrency: concurrency})
		if err != nil {
			t.Fatalf("ExportContext concurrency=%d failed: %v", concurrency, err)
		}
		return result
	}

	seq := run(1)
	par := run(8)

	if len(seq.ExportMeta.SectionsSucceeded) != len(par.ExportMeta.SectionsSucceeded) {
		t.Errorf("succeeded count differs: seq=%d par=%d", len(seq.ExportMeta.SectionsSucceeded), len(par.ExportMeta.SectionsSucceeded))
	}
	for i := range seq.ExportMeta.SectionsSucceeded {
		if seq.ExportMeta.SectionsSucceeded[i] != par.ExportMeta.SectionsSucceeded[i] {
			t.Errorf("section order differs at %d: seq=%q par=%q", i, seq.ExportMeta.SectionsSucceeded[i], par.ExportMeta.SectionsSucceeded[i])
		}
	}
	if len(seq.Pages) != len(par.Pages) || len(seq.Modules) != len(par.Modules) || len(seq.Assignments) != len(par.Assignments) {
		t.Error("section contents differ between sequential and concurrent runs")
	}
	if seq.ExportMeta.RequestCount != par.ExportMeta.RequestCount {
		t.Errorf("request count differs: seq=%d par=%d", seq.ExportMeta.RequestCount, par.ExportMeta.RequestCount)
	}
}

func TestExportContext_401CancelsExport(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()
	setupExportMock(mock)

	mock.On("GET", "/api/v1/courses/1", 401, map[string]any{
		"errors": []map[string]any{{"message": "unauthorized"}},
	})

	cfg := &config.ResolvedConfig{BaseURL: mock.URL(), Token: "test-token", Profile: "default"}
	_, err := ExportContext(context.Background(), canvas.NewClient(cfg.BaseURL, cfg.Token, "dev", 0, 0), "1", ExportContextOpts{Concurrency: 4})
	if err == nil {
		t.Fatal("expected error on course 401, got nil")
	}
	if !isAuthError(err) {
		t.Errorf("expected auth error, got: %v", err)
	}
}

func TestNewCoursesExportContextCmd_ConcurrencyFlag(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()
	setupExportMock(mock)

	cfg := &config.ResolvedConfig{BaseURL: mock.URL(), Token: "test-token", Profile: "default"}

	var buf bytes.Buffer
	cmd := newCoursesExportContextCmd()
	cmd.SetContext(WithConfig(context.Background(), cfg))
	cmd.SetOut(&buf)
	_ = cmd.Flags().Set("course", "1")
	_ = cmd.Flags().Set("include", "course,modules")
	_ = cmd.Flags().Set("concurrency", "2")

	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("export-context --concurrency failed: %v", err)
	}

	var result ExportResult
	if err := json.Unmarshal(buf.Bytes(), &result); err != nil {
		t.Fatalf("failed to parse JSON: %v", err)
	}
	if len(result.ExportMeta.SectionsSucceeded) != 2 {
		t.Errorf("expected 2 sections succeeded, got %d", len(result.ExportMeta.SectionsSucceeded))
	}
}

// setupBenchmarkMock registers list endpoints holding ~5000 items across
// sections (no modules/pages fanout) for BenchmarkExportContext.
func setupBenchmarkMock(mock *testutil.MockCanvas, totalItems int) {
	mock.On("GET", "/api/v1/courses/1", 200, map[string]any{
		"id": "1", "name": "Bench Course", "course_code": "BC101",
	})
	type listEndpoint struct {
		path  string
		query string // informational only; mock matches on path
	}
	endpoints := []listEndpoint{
		{"/api/v1/courses/1/tabs", ""},
		{"/api/v1/courses/1/assignments", ""},
		{"/api/v1/courses/1/assignment_groups", ""},
		{"/api/v1/courses/1/files", ""},
		{"/api/v1/courses/1/folders", ""},
		{"/api/v1/announcements", ""},
		{"/api/v1/courses/1/discussion_topics", ""},
		{"/api/v1/courses/1/quizzes", ""},
		{"/api/v1/courses/1/rubrics", ""},
		{"/api/v1/courses/1/enrollments", ""},
		{"/api/v1/courses/1/sections", ""},
		{"/api/v1/courses/1/students/submissions", ""},
	}
	perSection := totalItems / len(endpoints)
	for _, ep := range endpoints {
		items := make([]map[string]any, perSection)
		for i := range items {
			items[i] = map[string]any{
				"id":          i + 1,
				"name":        fmt.Sprintf("Item %d", i),
				"title":       fmt.Sprintf("Title %d", i),
				"description": "A reasonably long description string to make each item non-trivial in size.",
				"updated_at":  "2026-06-01T00:00:00Z",
				"published":   true,
				"position":    i,
			}
		}
		// Pre-marshal fixtures so the benchmark measures the client pipeline,
		// not the mock server's own encoding work.
		body, err := json.Marshal(items)
		if err != nil {
			panic(err)
		}
		mock.On("GET", ep.path, 200, string(body))
	}
}

func newNumberedPagesServer(tb testing.TB, path string, pageCount, itemsPerPage int) *httptest.Server {
	tb.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
		page := 1
		if rawPage := r.URL.Query().Get("page"); rawPage != "" {
			var err error
			page, err = strconv.Atoi(rawPage)
			if err != nil || page < 1 || page > pageCount {
				http.NotFound(w, r)
				return
			}
		}
		items := make([]map[string]any, itemsPerPage)
		for i := range items {
			id := (page-1)*itemsPerPage + i + 1
			items[i] = map[string]any{
				"id":          id,
				"name":        fmt.Sprintf("Item %d", id),
				"description": "A reasonably long description string to make each item non-trivial in size.",
				"updated_at":  "2026-06-01T00:00:00Z",
			}
		}
		links := make([]string, 0, 2)
		base := "http://" + r.Host + path
		if page < pageCount {
			links = append(links, fmt.Sprintf(`<%s?page=%d>; rel="next"`, base, page+1))
		}
		links = append(links, fmt.Sprintf(`<%s?page=%d>; rel="last"`, base, pageCount))
		w.Header().Set("Link", strings.Join(links, ","))
		w.Header().Set("Content-Type", "application/json")
		body, err := json.Marshal(items)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(body)
	}))
}

func benchmarkExportResult() *ExportResult {
	makeItems := func(offset, count int) []json.RawMessage {
		items := make([]json.RawMessage, count)
		for i := range items {
			id := offset + i + 1
			items[i] = json.RawMessage(fmt.Sprintf(`{"id":%d,"name":"Item %d","title":"Title %d","description":"A reasonably long description string to make each item non-trivial in size.","updated_at":"2026-06-01T00:00:00Z","published":true,"position":%d}`, id, id, id, id))
		}
		return items
	}
	return &ExportResult{
		Course:           json.RawMessage(`{"id":1,"name":"Bench Course","course_code":"BC101"}`),
		Tabs:             makeItems(0, 250),
		Modules:          makeItems(250, 250),
		Assignments:      makeItems(500, 500),
		AssignmentGroups: makeItems(1000, 250),
		Files:            makeItems(1250, 500),
		Folders:          makeItems(1750, 250),
		Pages:            makeItems(2000, 500),
		Announcements:    makeItems(2500, 250),
		Discussions:      makeItems(2750, 250),
		Quizzes:          makeItems(3000, 250),
		Rubrics:          makeItems(3250, 250),
		Enrollments:      makeItems(3500, 250),
		Sections:         makeItems(3750, 250),
		CalendarEvents:   makeItems(4000, 250),
		Submissions:      makeItems(4250, 500),
		Grades:           makeItems(4750, 250),
		ExportMeta: ExportMeta{
			GeneratedAt:       "2026-06-01T00:00:00Z",
			CourseID:          "1",
			SectionsRequested: []string{"course", "assignments"},
			SectionsSucceeded: []string{"course", "assignments"},
			RequestCount:      2,
			DurationMS:        1,
		},
	}
}

func TestExportResultMarshalJSONExactCapacity(t *testing.T) {
	result := benchmarkExportResult()
	out, err := result.MarshalJSON()
	if err != nil {
		t.Fatalf("MarshalJSON failed: %v", err)
	}
	if !json.Valid(out) {
		t.Fatal("MarshalJSON returned invalid JSON")
	}
	if cap(out) != len(out) {
		t.Errorf("expected exact output capacity, len=%d cap=%d", len(out), cap(out))
	}
}

func BenchmarkExportContextMarshalJSON(b *testing.B) {
	result := benchmarkExportResult()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := result.MarshalJSON()
		if err != nil {
			b.Fatalf("MarshalJSON failed: %v", err)
		}
		if len(out) == 0 {
			b.Fatal("empty output")
		}
	}
}

func BenchmarkExportContextFilterSince(b *testing.B) {
	items := benchmarkExportResult().Assignments
	since, err := time.Parse(time.RFC3339, "2026-01-01T00:00:00Z")
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		filtered := filterSince(items, since)
		if len(filtered) != len(items) {
			b.Fatalf("expected %d items, got %d", len(items), len(filtered))
		}
	}
}

func BenchmarkExportContextMultiPage(b *testing.B) {
	srv := newNumberedPagesServer(b, "/api/v1/courses/1/assignments", 8, 125)
	defer srv.Close()
	client := canvas.NewClient(srv.URL, "test-token", "dev", 0, 0)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		result, err := ExportContext(context.Background(), client, "1", ExportContextOpts{
			Include:     []string{"assignments"},
			Concurrency: 4,
		})
		if err != nil {
			b.Fatalf("ExportContext failed: %v", err)
		}
		if len(result.Assignments) != 1000 {
			b.Fatalf("expected 1000 assignments, got %d", len(result.Assignments))
		}
	}
}

func BenchmarkExportContext(b *testing.B) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()
	setupBenchmarkMock(mock, 5000)
	client := canvas.NewClient(mock.URL(), "test-token", "dev", 0, 0)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		result, err := ExportContext(context.Background(), client, "1", ExportContextOpts{Concurrency: 4})
		if err != nil {
			b.Fatalf("ExportContext failed: %v", err)
		}
		out, err := json.Marshal(result)
		if err != nil {
			b.Fatalf("marshal failed: %v", err)
		}
		if len(out) == 0 {
			b.Fatal("empty output")
		}
	}
}

func TestExportContext_DuplicateSectionsNoPanic(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()
	setupExportMock(mock)

	cfg := &config.ResolvedConfig{BaseURL: mock.URL(), Token: "test-token", Profile: "default"}
	result, err := ExportContext(context.Background(), canvas.NewClient(cfg.BaseURL, cfg.Token, "dev", 0, 0), "1", ExportContextOpts{
		Include: []string{"modules", "modules", "pages", "pages"},
	})
	if err != nil {
		t.Fatalf("ExportContext with duplicate sections failed: %v", err)
	}
	if len(result.ExportMeta.SectionsRequested) != 2 {
		t.Errorf("expected duplicate sections deduped to 2, got %v", result.ExportMeta.SectionsRequested)
	}
	if len(result.Modules) != 2 {
		t.Errorf("expected 2 modules, got %d", len(result.Modules))
	}
}

func TestExportContext_Pages401DoesNotFallBack(t *testing.T) {
	mock := testutil.NewMockCanvas()
	defer mock.Close()
	setupExportMock(mock)

	mock.On("GET", "/api/v1/courses/1/pages", 401, map[string]any{
		"errors": []map[string]any{{"message": "unauthorized"}},
	})

	cfg := &config.ResolvedConfig{BaseURL: mock.URL(), Token: "test-token", Profile: "default"}
	_, err := ExportContext(context.Background(), canvas.NewClient(cfg.BaseURL, cfg.Token, "dev", 0, 0), "1", ExportContextOpts{
		Include: []string{"pages", "modules"},
	})
	if err == nil {
		t.Fatal("expected auth error when pages list returns 401, got nil")
	}
	if !isAuthError(err) {
		t.Errorf("expected authError, got %T: %v", err, err)
	}
}
