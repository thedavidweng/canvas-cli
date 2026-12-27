package oauth

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (rt roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return rt(req)
}

func testRoundTripResponse(req *http.Request, status int) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader("")),
		Request:    req,
	}
}

func runConcurrentRoundTrips(t *testing.T, transport *Transport, workers int) {
	t.Helper()
	target := transport.Origin.String() + "/api/v1/courses"
	results := make(chan error, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			req, err := http.NewRequest(http.MethodGet, target, strings.NewReader(""))
			if err == nil {
				var resp *http.Response
				resp, err = transport.RoundTrip(req)
				if err == nil {
					if resp == nil {
						err = fmt.Errorf("missing response")
					} else {
						if resp.StatusCode != http.StatusOK {
							err = fmt.Errorf("status = %d, want 200", resp.StatusCode)
						}
						resp.Body.Close()
					}
				}
			}
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Error(err)
		}
	}
}

func TestTransportConcurrentRequestsOverlap(t *testing.T) {
	const workers = 8
	var active, maxActive atomic.Int32
	transport := &Transport{
		Origin: &url.URL{Scheme: "https", Host: "canvas.example"},
		Token:  "valid",
		Base: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			current := active.Add(1)
			for {
				max := maxActive.Load()
				if current <= max || maxActive.CompareAndSwap(max, current) {
					break
				}
			}
			time.Sleep(20 * time.Millisecond)
			active.Add(-1)
			return testRoundTripResponse(req, http.StatusOK), nil
		}),
	}
	runConcurrentRoundTrips(t, transport, workers)
	if got := maxActive.Load(); got != workers {
		t.Fatalf("max concurrent RoundTrips = %d, want %d", got, workers)
	}
}

func TestTransportConcurrent401RefreshesOnce(t *testing.T) {
	const workers = 8
	var expired, refreshes atomic.Int32
	release := make(chan struct{})
	transport := &Transport{
		Origin: &url.URL{Scheme: "https", Host: "canvas.example"},
		Token:  "expired",
		Base: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			if req.Header.Get("Authorization") != "Bearer refreshed" {
				if expired.Add(1) == workers {
					close(release)
				}
				select {
				case <-release:
					return testRoundTripResponse(req, http.StatusUnauthorized), nil
				case <-time.After(5 * time.Second):
					return testRoundTripResponse(req, http.StatusInternalServerError), nil
				}
			}
			return testRoundTripResponse(req, http.StatusOK), nil
		}),
		Refresh: func(context.Context) (string, error) {
			refreshes.Add(1)
			time.Sleep(20 * time.Millisecond)
			return "refreshed", nil
		},
	}
	runConcurrentRoundTrips(t, transport, workers)
	if got := expired.Load(); got != workers {
		t.Fatalf("expired requests = %d, want %d", got, workers)
	}
	if got := refreshes.Load(); got != 1 {
		t.Fatalf("refreshes = %d, want 1", got)
	}
}

func TestTransportConcurrent401RefreshFailureReturnsOriginalUnauthorized(t *testing.T) {
	const workers = 8
	var expired, refreshes atomic.Int32
	release := make(chan struct{})
	transport := &Transport{
		Origin: &url.URL{Scheme: "https", Host: "canvas.example"},
		Token:  "expired",
		Base: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			if expired.Add(1) == workers {
				close(release)
			}
			select {
			case <-release:
				return testRoundTripResponse(req, http.StatusUnauthorized), nil
			case <-time.After(5 * time.Second):
				return testRoundTripResponse(req, http.StatusInternalServerError), nil
			}
		}),
		Refresh: func(context.Context) (string, error) {
			refreshes.Add(1)
			time.Sleep(20 * time.Millisecond)
			return "", fmt.Errorf("refresh failed")
		},
	}
	target := transport.Origin.String() + "/api/v1/courses"
	type result struct {
		status int
		err    error
	}
	results := make(chan result, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			req, err := http.NewRequest(http.MethodGet, target, strings.NewReader(""))
			if err == nil {
				var resp *http.Response
				resp, err = transport.RoundTrip(req)
				if resp != nil {
					result := result{status: resp.StatusCode, err: err}
					resp.Body.Close()
					results <- result
					return
				}
			}
			results <- result{err: err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	errors, unauthorized := 0, 0
	for result := range results {
		if result.err != nil {
			errors++
			continue
		}
		if result.status == http.StatusUnauthorized {
			unauthorized++
		} else {
			t.Errorf("status = %d, want 401", result.status)
		}
	}
	if errors != 1 || unauthorized != workers-1 {
		t.Fatalf("errors=%d unauthorized=%d, want 1 error and %d unauthorized responses", errors, unauthorized, workers-1)
	}
	if got := refreshes.Load(); got != 1 {
		t.Fatalf("refreshes = %d, want 1", got)
	}
}

func TestTransportRefreshOnceAcrossClientsAndPages(t *testing.T) {
	refreshes, requests := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if requests > 1 && r.Header.Get("Authorization") != "Bearer replacement" {
			t.Error("replacement bearer not reused")
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	origin, _ := url.Parse(server.URL)
	transport := &Transport{Origin: origin, Token: "expired", Base: http.DefaultTransport, Refresh: func(context.Context) (string, error) { refreshes++; return "replacement", nil }}
	for range 2 {
		client := &http.Client{Transport: transport}
		resp, err := client.Get(server.URL + "/api/v1/courses")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 401 {
			t.Fatal(resp.StatusCode)
		}
	}
	if requests != 3 || refreshes != 1 {
		t.Fatalf("requests=%d refreshes=%d", requests, refreshes)
	}
}

func TestTransportReplaysBodyAndBlocksForeignOrigin(t *testing.T) {
	calls, refreshes := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, _ := io.ReadAll(r.Body)
		if string(body) != "mutation-body" {
			t.Error("body lost")
		}
		if calls == 1 {
			w.WriteHeader(401)
		}
	}))
	defer server.Close()
	origin, _ := url.Parse(server.URL)
	transport := &Transport{Origin: origin, Token: "old", Base: http.DefaultTransport, Refresh: func(context.Context) (string, error) { refreshes++; return "new", nil }}
	client := &http.Client{Transport: transport}
	resp, err := client.Post(server.URL, "text/plain", strings.NewReader("mutation-body"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if calls != 2 || refreshes != 1 {
		t.Fatal("body not replayed after refresh")
	}
	for _, foreign := range []string{"http://127.0.0.1:1/", "https://" + origin.Host + "/"} {
		if _, err := client.Get(foreign); err == nil {
			t.Fatal("foreign origin allowed")
		}
	}
	if calls != 2 || refreshes != 1 {
		t.Fatal("foreign origin triggered request/refresh")
	}
}

func TestTransportDoesNotReplayStreamingBody(t *testing.T) {
	refreshes, calls := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(401) }))
	defer server.Close()
	origin, _ := url.Parse(server.URL)
	transport := &Transport{Origin: origin, Token: "old", Base: http.DefaultTransport, Refresh: func(context.Context) (string, error) { refreshes++; return "new", nil }}
	client := &http.Client{Transport: transport}
	resp, err := client.Post(server.URL, "text/plain", io.NopCloser(strings.NewReader("stream")))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if refreshes != 0 || calls != 1 {
		t.Fatal("stream was refreshed or replayed")
	}
}

func TestTokenEndpointErrorsDoNotExposeCredentials(t *testing.T) {
	for _, scenario := range []string{"reject", "malformed", "redirect", "missing-access"} {
		t.Run(scenario, func(t *testing.T) {
			redirected := false
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirected = true }))
			defer target.Close()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch scenario {
				case "reject":
					w.WriteHeader(401)
					fmt.Fprint(w, "secret-access secret-refresh secret-client secret-code secret-verifier")
				case "malformed":
					fmt.Fprint(w, `{"access_token":"secret-access","expires_in":"secret-refresh"}`)
				case "redirect":
					http.Redirect(w, r, target.URL+"/?code=secret-code", http.StatusFound)
				case "missing-access":
					fmt.Fprint(w, `{"refresh_token":"secret-refresh"}`)
				}
			}))
			defer server.Close()
			client := Client{BaseURL: server.URL, ClientID: "client", ClientSecret: "secret-client"}
			_, err := client.Exchange(context.Background(), "secret-code", "secret-verifier")
			if err == nil {
				t.Fatal("expected error")
			}
			if strings.Contains(err.Error(), "secret-") || redirected {
				t.Fatal("credential leaked or redirect followed")
			}
		})
	}
}

func TestOAuthBaseURLSecurity(t *testing.T) {
	for _, raw := range []string{"http://canvas.example", "https://user@canvas.example", "https://canvas.example/path", "https://canvas.example?secret=value", "ftp://127.0.0.1"} {
		if _, err := ValidateBaseURL(raw); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}
