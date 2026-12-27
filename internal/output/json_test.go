package output

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestWriteJSON_NeverContainsToken(t *testing.T) {
	secretToken := "super-secret-token-12345"
	env := NewSuccess(nil, "courses.list")
	env.Meta.Profile = secretToken

	var buf bytes.Buffer
	if err := WriteJSON(&buf, &env, true); err != nil {
		t.Fatalf("WriteJSON error: %v", err)
	}

	output := buf.String()
	// The Envelope/Meta struct does not contain a Token field.
	// Verify by parsing and checking the structure does not leak tokens.
	var parsed map[string]any
	if err := json.Unmarshal([]byte(output), &parsed); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	// Walk the JSON to check no "token" key exists anywhere
	assertNoToken(t, parsed)
}

type jsonWriteRecorder struct {
	bytes.Buffer
	writes int
	err    error
}

func (w *jsonWriteRecorder) Write(p []byte) (int, error) {
	w.writes++
	if w.err != nil {
		return 0, w.err
	}
	return w.Buffer.Write(p)
}

func TestWriteJSONExactCompactOutput(t *testing.T) {
	env := NewSuccess(map[string]string{"html": "<>&"}, "test")
	env.Meta.RequestID = "fixed"

	var w jsonWriteRecorder
	if err := WriteJSON(&w, &env, false); err != nil {
		t.Fatalf("WriteJSON error: %v", err)
	}
	want := "{\"ok\":true,\"data\":{\"html\":\"\\u003c\\u003e\\u0026\"},\"meta\":{\"schema_version\":\"2026-07-25\",\"command\":\"test\",\"request_id\":\"fixed\",\"limit\":null}}\n"
	if got := w.String(); got != want {
		t.Errorf("WriteJSON output mismatch\ngot:  %q\nwant: %q", got, want)
	}
	if w.writes != 1 {
		t.Errorf("WriteJSON performed %d writes, want 1", w.writes)
	}
}

func TestWriteJSONExactPrettyOutput(t *testing.T) {
	env := NewSuccess(nil, "x")
	env.Meta.RequestID = "fixed"

	var w jsonWriteRecorder
	if err := WriteJSON(&w, &env, true); err != nil {
		t.Fatalf("WriteJSON error: %v", err)
	}
	want := "{\n" +
		"  \"ok\": true,\n" +
		"  \"meta\": {\n" +
		"    \"schema_version\": \"2026-07-25\",\n" +
		"    \"command\": \"x\",\n" +
		"    \"request_id\": \"fixed\",\n" +
		"    \"limit\": null\n" +
		"  }\n" +
		"}\n"
	if got := w.String(); got != want {
		t.Errorf("WriteJSON output mismatch\ngot:  %q\nwant: %q", got, want)
	}
	if w.writes != 1 {
		t.Errorf("WriteJSON performed %d writes, want 1", w.writes)
	}
}

func TestWriteJSONWriteErrorPropagates(t *testing.T) {
	wantErr := errors.New("write failed")
	env := NewSuccess(nil, "x")
	w := &jsonWriteRecorder{err: wantErr}
	if err := WriteJSON(w, &env, false); !errors.Is(err, wantErr) {
		t.Errorf("WriteJSON error = %v, want %v", err, wantErr)
	}
}

func assertNoToken(t *testing.T, v any) {
	t.Helper()
	switch val := v.(type) {
	case map[string]any:
		for k, vv := range val {
			if strings.EqualFold(k, "token") {
				t.Errorf("JSON output contains key %q", k)
			}
			assertNoToken(t, vv)
		}
	case []any:
		for _, vv := range val {
			assertNoToken(t, vv)
		}
	}
}
