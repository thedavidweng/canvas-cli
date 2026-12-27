package oauth

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	benchmarkWorkers = 8
	benchmarkLatency = 25 * time.Millisecond
	benchmarkURL     = "https://canvas.example/api/v1/courses"
)

func benchmarkOrigin() *url.URL {
	return &url.URL{Scheme: "https", Host: "canvas.example"}
}

func runBenchmarkBatch(b *testing.B, transport *Transport) {
	b.Helper()
	var wg sync.WaitGroup
	var failures atomic.Int32
	start := make(chan struct{})
	for range benchmarkWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			req, err := http.NewRequest(http.MethodGet, benchmarkURL, strings.NewReader(""))
			if err != nil {
				failures.Add(1)
				return
			}
			resp, err := transport.RoundTrip(req)
			if err != nil || resp == nil {
				failures.Add(1)
				return
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				failures.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	if failed := failures.Load(); failed != 0 {
		b.Fatalf("concurrent requests failed: %d", failed)
	}
}

func BenchmarkOAuthTransportConcurrent(b *testing.B) {
	transport := &Transport{
		Origin: benchmarkOrigin(),
		Token:  "valid",
		Base: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			time.Sleep(benchmarkLatency)
			return testRoundTripResponse(req, http.StatusOK), nil
		}),
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		runBenchmarkBatch(b, transport)
	}
}

func BenchmarkOAuthTransportConcurrent401Singleflight(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var refreshes atomic.Int32
		transport := &Transport{
			Origin: benchmarkOrigin(),
			Token:  "expired",
			Base: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				time.Sleep(benchmarkLatency)
				status := http.StatusUnauthorized
				if req.Header.Get("Authorization") == "Bearer refreshed" {
					status = http.StatusOK
				}
				return testRoundTripResponse(req, status), nil
			}),
			Refresh: func(context.Context) (string, error) {
				time.Sleep(benchmarkLatency)
				refreshes.Add(1)
				return "refreshed", nil
			},
		}
		runBenchmarkBatch(b, transport)
		if got := refreshes.Load(); got != 1 {
			b.Fatalf("refreshes = %d, want 1", got)
		}
	}
}
