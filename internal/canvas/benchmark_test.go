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

type benchmarkItem struct {
	ID            int    `json:"id"`
	Name          string `json:"name"`
	Email         string `json:"email"`
	WorkflowState string `json:"workflow_state"`
}

func benchmarkItemsPayload() []byte {
	payload := bytes.Repeat([]byte(`{"id":123,"name":"Introduction to Canvas","email":"canvas@example.com","workflow_state":"available"},`), 999)
	payload = append([]byte{'['}, payload...)
	return append(payload, []byte(`{"id":123,"name":"Introduction to Canvas","email":"canvas@example.com","workflow_state":"available"}]`)...)
}

func benchmarkSinglePageClient(payload []byte) *Client {
	client := NewClient("https://canvas.example.com", "tok", "bench", time.Minute, 0)
	client.SetHTTPClient(&http.Client{Transport: benchmarkRoundTripper(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(bytes.NewReader(payload)),
			Request:    req,
		}, nil
	})})
	return client
}

func BenchmarkPaginateInto(b *testing.B) {
	client := benchmarkSinglePageClient(benchmarkItemsPayload())

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var items []benchmarkItem
		if _, err := paginateInto(context.Background(), client, "/api/v1/courses", nil, 0, 100, &items); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkListTyped(b *testing.B) {
	client := benchmarkSinglePageClient(benchmarkItemsPayload())

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		items, _, err := List[benchmarkItem](context.Background(), client, "/api/v1/courses", nil, 100)
		if err != nil {
			b.Fatal(err)
		}
		if len(items) != 1000 {
			b.Fatalf("len(items) = %d, want 1000", len(items))
		}
	}
}

func BenchmarkIsCookieSessionExpired(b *testing.B) {
	body := bytes.Repeat([]byte("session validation failed "), 40)
	resp := &http.Response{
		StatusCode: http.StatusUnauthorized,
		Header:     make(http.Header),
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !IsCookieSessionExpired(resp, body, "https://canvas.example.com") {
			b.Fatal("expected session expiry")
		}
	}
}

func BenchmarkPaginateParallel(b *testing.B) {
	type item struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}

	const totalPages = 10
	const perPage = 100
	const latency = 50 * time.Millisecond

	pagePayload := func(page int) []byte {
		var buf bytes.Buffer
		buf.WriteByte('[')
		for i := 0; i < perPage; i++ {
			if i > 0 {
				buf.WriteByte(',')
			}
			fmt.Fprintf(&buf, `{"id":%d,"name":"item-%d-%d"}`, (page-1)*perPage+i+1, page, i)
		}
		buf.WriteByte(']')
		return buf.Bytes()
	}

	makeTransport := func(numbered bool) benchmarkRoundTripper {
		return func(req *http.Request) (*http.Response, error) {
			time.Sleep(latency)
			page := 1
			if p := req.URL.Query().Get("page"); p != "" {
				_, _ = fmt.Sscanf(p, "%d", &page)
			}
			header := make(http.Header)
			base := "https://canvas.example.com/api/v1/items?per_page=100"
			if page < totalPages {
				if numbered {
					header.Set("Link", fmt.Sprintf(`<%s&page=%d>; rel="next", <%s&page=%d>; rel="last"`, base, page+1, base, totalPages))
				} else {
					header.Set("Link", fmt.Sprintf(`<%s&page=%d>; rel="next"`, base, page+1))
				}
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     header,
				Body:       io.NopCloser(bytes.NewReader(pagePayload(page))),
				Request:    req,
			}, nil
		}
	}

	run := func(b *testing.B, numbered bool, concurrency int) {
		client := NewClient("https://canvas.example.com", "tok", "bench", time.Minute, 0)
		client.SetHTTPClient(&http.Client{Transport: makeTransport(numbered)})
		prev := parallelPageConcurrency
		parallelPageConcurrency = concurrency
		defer func() { parallelPageConcurrency = prev }()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			var items []item
			meta, err := paginateInto(context.Background(), client, "/api/v1/items", nil, 0, 100, &items)
			if err != nil {
				b.Fatal(err)
			}
			if len(items) != totalPages*perPage {
				b.Fatalf("len(items) = %d, want %d", len(items), totalPages*perPage)
			}
			if meta.RequestCount != totalPages {
				b.Fatalf("RequestCount = %d, want %d", meta.RequestCount, totalPages)
			}
		}
	}

	b.Run("serial", func(b *testing.B) { run(b, false, 4) })
	b.Run("parallel-conc4", func(b *testing.B) { run(b, true, 4) })
}
