package canvas

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParseLinkHeaderNextAndPrev(t *testing.T) {
	header := `<https://canvas.example.com/api/v1/courses?page=2>; rel="next", <https://canvas.example.com/api/v1/courses?page=1>; rel="prev"`
	links := ParseLinkHeader(header)

	if links["next"] != "https://canvas.example.com/api/v1/courses?page=2" {
		t.Errorf("next = %q, want %q", links["next"], "https://canvas.example.com/api/v1/courses?page=2")
	}
	if links["prev"] != "https://canvas.example.com/api/v1/courses?page=1" {
		t.Errorf("prev = %q, want %q", links["prev"], "https://canvas.example.com/api/v1/courses?page=1")
	}
}

func TestParseLinkHeaderCaseInsensitive(t *testing.T) {
	header := `<https://canvas.example.com/api/v1/courses?page=3>; rel="Next"`
	links := ParseLinkHeader(header)

	if links["next"] != "https://canvas.example.com/api/v1/courses?page=3" {
		t.Errorf("next = %q, want %q", links["next"], "https://canvas.example.com/api/v1/courses?page=3")
	}
}

func TestParseLinkHeaderEmpty(t *testing.T) {
	links := ParseLinkHeader("")
	if len(links) != 0 {
		t.Errorf("expected empty map, got %d entries", len(links))
	}
}

func TestParseLinkHeaderLast(t *testing.T) {
	header := `<https://canvas.example.com/api/v1/courses?page=5>; rel="last"`
	links := ParseLinkHeader(header)
	if links["last"] != "https://canvas.example.com/api/v1/courses?page=5" {
		t.Errorf("last = %q, want %q", links["last"], "https://canvas.example.com/api/v1/courses?page=5")
	}
}

func TestPaginateFollowsNextUntilExhausted(t *testing.T) {
	type item struct {
		ID string `json:"id"`
	}

	page := 0
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page++
		var items []item
		switch page {
		case 1:
			items = []item{{ID: "1"}, {ID: "2"}}
			w.Header().Set("Link", fmt.Sprintf(`<%s/api/v1/items?page=2>; rel="next"`, srv.URL))
		case 2:
			items = []item{{ID: "3"}}
			// No Link header = last page
		default:
			items = []item{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(items)
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)
	items, meta, err := Paginate[item](context.Background(), c, "/api/v1/items", nil, 0, 100)
	if err != nil {
		t.Fatalf("Paginate() error: %v", err)
	}

	if len(items) != 3 {
		t.Errorf("len(items) = %d, want 3", len(items))
	}
	if meta.RequestCount != 2 {
		t.Errorf("RequestCount = %d, want 2", meta.RequestCount)
	}
	if meta.TotalItems != 3 {
		t.Errorf("TotalItems = %d, want 3", meta.TotalItems)
	}
	if !meta.Paginated {
		t.Error("Paginated should be true")
	}
}

func TestPaginateRespectsLimit(t *testing.T) {
	type item struct {
		ID string `json:"id"`
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		items := []item{{ID: "1"}, {ID: "2"}, {ID: "3"}}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(items)
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)
	items, meta, err := Paginate[item](context.Background(), c, "/api/v1/items", nil, 2, 100)
	if err != nil {
		t.Fatalf("Paginate() error: %v", err)
	}

	if len(items) != 2 {
		t.Errorf("len(items) = %d, want 2", len(items))
	}
	if meta.TotalItems != 2 {
		t.Errorf("TotalItems = %d, want 2", meta.TotalItems)
	}
	if meta.Limit != 2 {
		t.Errorf("Limit = %d, want 2", meta.Limit)
	}
}

func TestPaginateEmptyFirstPage(t *testing.T) {
	type item struct {
		ID string `json:"id"`
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]item{})
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)
	items, meta, err := Paginate[item](context.Background(), c, "/api/v1/items", nil, 0, 100)
	if err != nil {
		t.Fatalf("Paginate() error: %v", err)
	}

	if len(items) != 0 {
		t.Errorf("len(items) = %d, want 0", len(items))
	}
	if meta.RequestCount != 1 {
		t.Errorf("RequestCount = %d, want 1", meta.RequestCount)
	}
	if meta.TotalItems != 0 {
		t.Errorf("TotalItems = %d, want 0", meta.TotalItems)
	}
}

func TestPaginateMissingLinkHeaderIsSinglePage(t *testing.T) {
	type item struct {
		ID string `json:"id"`
	}

	reqCount := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqCount++
		items := []item{{ID: "a"}, {ID: "b"}}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(items)
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)
	items, meta, err := Paginate[item](context.Background(), c, "/api/v1/items", nil, 0, 100)
	if err != nil {
		t.Fatalf("Paginate() error: %v", err)
	}

	if len(items) != 2 {
		t.Errorf("len(items) = %d, want 2", len(items))
	}
	if reqCount != 1 {
		t.Errorf("request count = %d, want 1", reqCount)
	}
	if meta.RequestCount != 1 {
		t.Errorf("RequestCount = %d, want 1", meta.RequestCount)
	}
}

func TestPaginatePassesPageSizeQuery(t *testing.T) {
	type item struct {
		ID string `json:"id"`
	}

	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		items := []item{{ID: "1"}}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(items)
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)
	_, _, err := Paginate[item](context.Background(), c, "/api/v1/items", nil, 0, 50)
	if err != nil {
		t.Fatalf("Paginate() error: %v", err)
	}

	parsed, _ := url.ParseQuery(gotQuery)
	if parsed.Get("per_page") != "50" {
		t.Errorf("per_page = %q, want %q", parsed.Get("per_page"), "50")
	}
}

func TestPaginate_APIErrorResponse(t *testing.T) {
	type item struct {
		ID string `json:"id"`
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"invalid parameter"}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)
	_, _, err := Paginate[item](context.Background(), c, "/api/v1/items", nil, 0, 100)
	if err == nil {
		t.Fatal("expected error for API error response")
	}
	if !strings.Contains(err.Error(), "api error") {
		t.Errorf("error = %q, want it to contain 'api error'", err.Error())
	}
}

func TestPaginate_APIErrorWithCookieAuth(t *testing.T) {
	type item struct {
		ID string `json:"id"`
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"Unauthorized"}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "", "0.1.0", 5*time.Second, 0).WithCookie("cookie", "")
	_, meta, err := Paginate[item](context.Background(), c, "/api/v1/items", nil, 0, 100)
	if err == nil {
		t.Fatal("expected error for 401 response")
	}
	if meta.RequestCount != 1 {
		t.Errorf("RequestCount = %d, want 1", meta.RequestCount)
	}
}

func TestPaginate_LimitTruncatesPageItems(t *testing.T) {
	type item struct {
		ID string `json:"id"`
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		items := []item{{ID: "1"}, {ID: "2"}, {ID: "3"}, {ID: "4"}, {ID: "5"}}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(items)
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)
	items, meta, err := Paginate[item](context.Background(), c, "/api/v1/items", nil, 3, 100)
	if err != nil {
		t.Fatalf("Paginate() error: %v", err)
	}

	if len(items) != 3 {
		t.Errorf("len(items) = %d, want 3", len(items))
	}
	if meta.TotalItems != 3 {
		t.Errorf("TotalItems = %d, want 3", meta.TotalItems)
	}
}

func TestPaginate_RelativeNextURL(t *testing.T) {
	type item struct {
		ID string `json:"id"`
	}

	page := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page++
		var items []item
		switch page {
		case 1:
			items = []item{{ID: "1"}, {ID: "2"}}
			// Use a relative path (not an absolute URL) in the Link header.
			w.Header().Set("Link", `</api/v1/items?page=2>; rel="next"`)
		case 2:
			items = []item{{ID: "3"}}
			// No Link header = last page
		default:
			items = []item{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(items)
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)
	items, meta, err := Paginate[item](context.Background(), c, "/api/v1/items", nil, 0, 100)
	if err != nil {
		t.Fatalf("Paginate() error: %v", err)
	}

	if len(items) != 3 {
		t.Errorf("len(items) = %d, want 3", len(items))
	}
	if meta.RequestCount != 2 {
		t.Errorf("RequestCount = %d, want 2", meta.RequestCount)
	}
}

func TestParseLinkHeader_MissingAngleBrackets(t *testing.T) {
	header := `https://canvas.example.com/api/v1/courses?page=2; rel="next"`
	links := ParseLinkHeader(header)
	if len(links) != 0 {
		t.Errorf("expected empty map for malformed link, got %d entries", len(links))
	}
}

func TestParseLinkHeader_NoRelAttribute(t *testing.T) {
	header := `<https://canvas.example.com/api/v1/courses?page=2>; title="next"`
	links := ParseLinkHeader(header)
	if len(links) != 0 {
		t.Errorf("expected empty map for link without rel, got %d entries", len(links))
	}
}

func TestPaginateContextCancellation(t *testing.T) {
	type item struct {
		ID string `json:"id"`
	}

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		items := []item{{ID: "1"}}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Link", fmt.Sprintf(`<%s/api/v1/items?page=2>; rel="next"`, srv.URL))
		_ = json.NewEncoder(w).Encode(items)
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	_, _, err := Paginate[item](ctx, c, "/api/v1/items", nil, 0, 100)
	if err == nil {
		t.Fatal("expected error from canceled context, got nil")
	}
}

func parallelTestServer(t *testing.T, totalPages, failPage int) *httptest.Server {
	t.Helper()
	type item struct {
		ID string `json:"id"`
	}
	_ = item{}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := 1
		if p := r.URL.Query().Get("page"); p != "" {
			_, _ = fmt.Sscanf(p, "%d", &page)
		}
		if page == failPage {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"boom"}`))
			return
		}
		base := "/api/v1/items?per_page=2"
		if page < totalPages {
			w.Header().Set("Link", fmt.Sprintf(`<%s&page=%d>; rel="next", <%s&page=%d>; rel="last"`, base, page+1, base, totalPages))
		}
		w.Header().Set("Content-Type", "application/json")
		items := make([]map[string]string, 0, 2)
		for i := 0; i < 2; i++ {
			items = append(items, map[string]string{"id": fmt.Sprintf("p%d-%d", page, i)})
		}
		_ = json.NewEncoder(w).Encode(items)
	}))
}

func TestPaginateParallelPreservesOrder(t *testing.T) {
	type item struct {
		ID string `json:"id"`
	}
	srv := parallelTestServer(t, 6, 0)
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)
	items, meta, err := Paginate[item](context.Background(), c, "/api/v1/items", nil, 0, 100)
	if err != nil {
		t.Fatalf("Paginate() error: %v", err)
	}
	if len(items) != 12 {
		t.Fatalf("len(items) = %d, want 12", len(items))
	}
	for i, it := range items {
		page := i/2 + 1
		want := fmt.Sprintf("p%d-%d", page, i%2)
		if it.ID != want {
			t.Errorf("items[%d].ID = %q, want %q (order not preserved)", i, it.ID, want)
		}
	}
	if meta.RequestCount != 6 {
		t.Errorf("RequestCount = %d, want 6", meta.RequestCount)
	}
	if meta.TotalItems != 12 {
		t.Errorf("TotalItems = %d, want 12", meta.TotalItems)
	}
}

func TestPaginateParallelErrorInPageOrder(t *testing.T) {
	type item struct {
		ID string `json:"id"`
	}
	srv := parallelTestServer(t, 6, 3)
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)
	_, _, err := Paginate[item](context.Background(), c, "/api/v1/items", nil, 0, 100)
	if err == nil {
		t.Fatal("expected error from failing page 3")
	}
	if !strings.Contains(err.Error(), "api error") {
		t.Errorf("error = %q, want it to contain 'api error'", err.Error())
	}
}

func TestPaginateParallelRespectsLimit(t *testing.T) {
	type item struct {
		ID string `json:"id"`
	}
	srv := parallelTestServer(t, 10, 0)
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)
	items, meta, err := Paginate[item](context.Background(), c, "/api/v1/items", nil, 5, 100)
	if err != nil {
		t.Fatalf("Paginate() error: %v", err)
	}
	if len(items) != 5 {
		t.Errorf("len(items) = %d, want 5", len(items))
	}
	if meta.TotalItems != 5 {
		t.Errorf("TotalItems = %d, want 5", meta.TotalItems)
	}
	for i, it := range items {
		page := i/2 + 1
		want := fmt.Sprintf("p%d-%d", page, i%2)
		if it.ID != want {
			t.Errorf("items[%d].ID = %q, want %q", i, it.ID, want)
		}
	}
}

func TestPaginateParallelSmallLimitFallsBackToSerial(t *testing.T) {
	type item struct {
		ID string `json:"id"`
	}
	reqCount := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqCount++
		page := 1
		if p := r.URL.Query().Get("page"); p != "" {
			_, _ = fmt.Sscanf(p, "%d", &page)
		}
		if page < 5 {
			w.Header().Set("Link", fmt.Sprintf(`</api/v1/items?per_page=100&page=%d>; rel="next", </api/v1/items?per_page=100&page=5>; rel="last"`, page+1))
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]item{{ID: fmt.Sprintf("p%d", page)}})
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)
	// limit 2 <= pageSize 100: serial path, stops as soon as limit met.
	items, _, err := Paginate[item](context.Background(), c, "/api/v1/items", nil, 2, 100)
	if err != nil {
		t.Fatalf("Paginate() error: %v", err)
	}
	if len(items) != 2 {
		t.Errorf("len(items) = %d, want 2", len(items))
	}
	if reqCount != 2 {
		t.Errorf("request count = %d, want 2 (serial stops early)", reqCount)
	}
}

func TestPaginateBookmarkPaginationStaysSerial(t *testing.T) {
	type item struct {
		ID string `json:"id"`
	}
	var mu sync.Mutex
	inFlight := 0
	maxInFlight := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		inFlight++
		if inFlight > maxInFlight {
			maxInFlight = inFlight
		}
		mu.Unlock()
		defer func() { mu.Lock(); inFlight--; mu.Unlock() }()
		time.Sleep(20 * time.Millisecond)
		page := r.URL.Query().Get("page")
		if page == "" {
			w.Header().Set("Link", `</api/v1/items?page=abc123>; rel="next"`)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]item{{ID: "x"}})
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)
	items, meta, err := Paginate[item](context.Background(), c, "/api/v1/items", nil, 0, 100)
	if err != nil {
		t.Fatalf("Paginate() error: %v", err)
	}
	if len(items) != 2 {
		t.Errorf("len(items) = %d, want 2", len(items))
	}
	if meta.RequestCount != 2 {
		t.Errorf("RequestCount = %d, want 2", meta.RequestCount)
	}
	if maxInFlight != 1 {
		t.Errorf("maxInFlight = %d, want 1 (opaque bookmark pagination must be serial)", maxInFlight)
	}
}

func TestPaginateParallelContextCancellation(t *testing.T) {
	type item struct {
		ID string `json:"id"`
	}
	srv := parallelTestServer(t, 8, 0)
	defer srv.Close()

	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := Paginate[item](ctx, c, "/api/v1/items", nil, 0, 100)
	if err == nil {
		t.Fatal("expected error from canceled context")
	}
}

func TestNumberedLastPage(t *testing.T) {
	cases := []struct {
		url  string
		page int
		ok   bool
	}{
		{"https://x/api/v1/items?page=5&per_page=100", 5, true},
		{"https://x/api/v1/items?per_page=100&page=12", 12, true},
		{"/api/v1/items?page=3", 3, true},
		{"https://x/api/v1/items?page=abc", 0, false},
		{"https://x/api/v1/items?per_page=100", 0, false},
		{"https://x/api/v1/items?page=0", 0, false},
		{"://bad-url", 0, false},
	}
	for _, tc := range cases {
		page, ok := numberedLastPage(tc.url)
		if page != tc.page || ok != tc.ok {
			t.Errorf("numberedLastPage(%q) = %d, %v; want %d, %v", tc.url, page, ok, tc.page, tc.ok)
		}
	}
}

func TestClampConcurrency(t *testing.T) {
	for in, want := range map[int]int{0: 1, -5: 1, 1: 1, 4: 4, 8: 8, 12: 8} {
		if got := clampConcurrency(in); got != want {
			t.Errorf("clampConcurrency(%d) = %d, want %d", in, got, want)
		}
	}
}
