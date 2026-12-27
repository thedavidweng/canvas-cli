package audit

import (
	"path/filepath"
	"testing"
)

var hashBodySink string

func BenchmarkAuditorWriteEvent(b *testing.B) {
	path := filepath.Join(b.TempDir(), "audit.jsonl")
	auditor := NewAuditor(path, true)
	event := testEvent()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := auditor.WriteEvent(event); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkHashBody(b *testing.B) {
	body := `{"submission":{"body":"Benchmark body for hashing.","submission_type":"online_text_entry"}}`

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		hashBodySink = HashBody(body)
	}
}
