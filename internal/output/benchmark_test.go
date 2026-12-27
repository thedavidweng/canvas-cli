package output

import (
	"fmt"
	"io"
	"testing"
)

func BenchmarkTableRender(b *testing.B) {
	table := Table{
		Headers: []string{"ID", "Course", "Assignment", "State", "Due", "Score"},
		Rows:    make([][]string, 1000),
	}
	for i := range table.Rows {
		table.Rows[i] = []string{
			fmt.Sprintf("%d", 100000+i),
			"Introduction to Computer Science",
			fmt.Sprintf("Homework %02d", i%47),
			"submitted",
			"2026-07-25T23:59:00Z",
			fmt.Sprintf("%d/100", i%101),
		}
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := table.Render(io.Discard, true); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkWriteJSON(b *testing.B) {
	envelope := NewSuccess(map[string]any{
		"id":      "12345",
		"name":    "Introduction to Computer Science",
		"active":  true,
		"modules": []string{"week-1", "week-2", "week-3"},
	}, "courses.list")

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := WriteJSON(io.Discard, &envelope, false); err != nil {
			b.Fatal(err)
		}
	}
}
