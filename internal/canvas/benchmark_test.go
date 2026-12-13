package canvas

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"
)

type benchmarkRoundTripper func(*http.Request) (*http.Response, error)

func (f benchmarkRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func BenchmarkParseLinkHeader(b *testing.B) {
	header := `<https://school.instructure.com/api/v1/courses/1/topics?page=2>; rel="next", <https://school.instructure.com/api/v1/courses/1/topics?page=1>; rel="prev", <https://school.instructure.com/api/v1/courses/1/topics?page=1>; rel="first", <https://school.instructure.com/api/v1/courses/1/topics?page=5>; rel="last"`
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ParseLinkHeader(header)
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

func BenchmarkPaginateInto(b *testing.B) {
	type item struct {
		ID            int    `json:"id"`
		Name          string `json:"name"`
		Email         string `json:"email"`
		WorkflowState string `json:"workflow_state"`
	}

	payload := bytes.Repeat([]byte(`{"id":123,"name":"Introduction to Canvas","email":"canvas@example.com","workflow_state":"available"},`), 999)
	payload = append([]byte{'['}, payload...)
	payload = append(payload, []byte(`{"id":123,"name":"Introduction to Canvas","email":"canvas@example.com","workflow_state":"available"}]`)...)

	client := NewClient("https://canvas.example.com", "tok", "bench", time.Minute, 0)
	client.SetHTTPClient(&http.Client{Transport: benchmarkRoundTripper(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(bytes.NewReader(payload)),
			Request:    req,
		}, nil
	})})

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var items []item
		if _, err := paginateInto(context.Background(), client, "/api/v1/courses", nil, 0, 100, &items); err != nil {
			b.Fatal(err)
		}
	}
}
