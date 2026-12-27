package output

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

type tableWriteRecorder struct {
	bytes.Buffer
	writes int
	err    error
}

func (w *tableWriteRecorder) Write(p []byte) (int, error) {
	w.writes++
	if w.err != nil {
		return 0, w.err
	}
	return w.Buffer.Write(p)
}

func TestRenderExactPlainOutput(t *testing.T) {
	tests := []struct {
		name  string
		table Table
		want  string
	}{
		{
			name: "ascii",
			table: Table{
				Headers: []string{"ID", "Name"},
				Rows:    [][]string{{"1", "Ada"}, {"22", "Bo"}},
			},
			want: "ID  Name\n" +
				"--  ----\n" +
				"1   Ada \n" +
				"22  Bo  \n",
		},
		{
			name: "unicode width behavior",
			table: Table{
				Headers: []string{"ID", "Name", "State"},
				Rows:    [][]string{{"1", "é", "你好"}, {"1234", "A very long name", "x"}, {"2", "short"}},
			},
			want: "ID    Name              State \n" +
				"----  ----------------  ------\n" +
				"1     é                 你好    \n" +
				"1234  A very long name  x     \n" +
				"2     short                   \n",
		},
		{
			name: "irregular rows",
			table: Table{
				Headers: []string{"A", "B"},
				Rows:    [][]string{{"longer-than-header", "", "ignored-extra"}, {"x"}},
			},
			want: "A                   B\n" +
				"------------------  -\n" +
				"longer-than-header   \n" +
				"x                    \n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var w tableWriteRecorder
			if err := tt.table.Render(&w, true); err != nil {
				t.Fatalf("Render error: %v", err)
			}
			if got := w.String(); got != tt.want {
				t.Errorf("Render output mismatch\ngot:  %q\nwant: %q", got, tt.want)
			}
			if w.writes != 1 {
				t.Errorf("Render performed %d writes, want 1", w.writes)
			}
		})
	}
}

func TestRenderExactANSIBoldHeaders(t *testing.T) {
	table := Table{
		Headers: []string{"ID", "Name"},
		Rows:    [][]string{{"100", "Ada"}},
	}
	got := table.render(true)
	want := "\x1b[1mID \x1b[0m  \x1b[1mName\x1b[0m\n" +
		"---  ----\n" +
		"100  Ada \n"
	if string(got) != want {
		t.Errorf("colored render mismatch\ngot:  %q\nwant: %q", string(got), want)
	}
	if cap(got) != len(got) {
		t.Errorf("render buffer capacity = %d, want exact length %d", cap(got), len(got))
	}
}

func TestRenderLongPadding(t *testing.T) {
	cell := strings.Repeat("x", 70)
	table := Table{Headers: []string{"A"}, Rows: [][]string{{cell}}}
	var w tableWriteRecorder
	if err := table.Render(&w, true); err != nil {
		t.Fatalf("Render error: %v", err)
	}
	want := "A" + strings.Repeat(" ", 69) + "\n" +
		strings.Repeat("-", 70) + "\n" +
		cell + "\n"
	if got := w.String(); got != want {
		t.Errorf("Render output mismatch\ngot:  %q\nwant: %q", got, want)
	}
}

func TestRenderWriteErrorPropagates(t *testing.T) {
	wantErr := errors.New("write failed")
	w := &tableWriteRecorder{err: wantErr}
	err := (Table{Headers: []string{"A"}}).Render(w, true)
	if !errors.Is(err, wantErr) {
		t.Errorf("Render error = %v, want %v", err, wantErr)
	}
}

func TestRenderEmptyHeadersDoesNotWrite(t *testing.T) {
	var w tableWriteRecorder
	if err := (Table{}).Render(&w, true); err != nil {
		t.Fatalf("Render error: %v", err)
	}
	if w.writes != 0 {
		t.Errorf("Render performed %d writes for empty headers, want 0", w.writes)
	}
}
