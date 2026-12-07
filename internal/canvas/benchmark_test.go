package canvas

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func BenchmarkParseLinkHeader(b *testing.B) {
	header := `<https://school.instructure.com/api/v1/courses/1/topics?page=2>; rel="next", <https://school.instructure.com/api/v1/courses/1/topics?page=1>; rel="prev", <https://school.instructure.com/api/v1/courses/1/topics?page=1>; rel="first", <https://school.instructure.com/api/v1/courses/1/topics?page=5>; rel="last"`
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ParseLinkHeader(header)
	}
}

func BenchmarkPaginateInto(b *testing.B) {
	type item struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	items := make([]item, 100)
	for i := range items {
		items[i] = item{ID: fmt.Sprintf("%d", i), Name: "benchmark item"}
	}
	payload, err := json.Marshal(items)
	if err != nil {
		b.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(payload)
	}))
	defer srv.Close()
	client := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var decoded []item
		if _, err := paginateInto(context.Background(), client, "/api/v1/items", nil, 0, 100, &decoded); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkBackoffDelay(b *testing.B) {
	for attempt := range 5 {
		b.Run(fmt.Sprintf("attempt-%d", attempt), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				backoffDelay(attempt)
			}
		})
	}
}

func BenchmarkCaptureRateMeta(b *testing.B) {
	resp := &http.Response{
		Header: http.Header{
			"X-Request-Cost":         []string{"1.5"},
			"X-Rate-Limit-Remaining": []string{"42.0"},
		},
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		CaptureRateMeta(resp)
	}
}
