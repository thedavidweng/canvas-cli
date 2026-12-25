package canvas

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The server caps each page at 2 items even when per_page asks for more.
func cappedPageServer(t *testing.T, totalPages int, seen *sync.Map) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := 1
		if p := r.URL.Query().Get("page"); p != "" {
			_, _ = fmt.Sscanf(p, "%d", &page)
		}
		if seen != nil {
			seen.Store(page, true)
		}
		base := "/api/v1/items?per_page=100"
		if page < totalPages {
			w.Header().Set("Link", fmt.Sprintf(`<%s&page=%d>; rel="next", <%s&page=%d>; rel="last"`, base, page+1, base, totalPages))
		} else {
			w.Header().Set("Link", fmt.Sprintf(`<%s&page=%d>; rel="last"`, base, totalPages))
		}
		w.Header().Set("Content-Type", "application/json")
		items := []map[string]string{{"id": fmt.Sprintf("p%d-0", page)}, {"id": fmt.Sprintf("p%d-1", page)}}
		_ = json.NewEncoder(w).Encode(items)
	}))
}

func TestPaginateParallelLimitWhenServerCapsPageSize(t *testing.T) {
	type item struct {
		ID string `json:"id"`
	}
	srv := cappedPageServer(t, 10, nil)
	defer srv.Close()
	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)
	items, _, err := Paginate[item](context.Background(), c, "/api/v1/items", nil, 7, 3)
	if err != nil {
		t.Fatalf("Paginate() error: %v", err)
	}
	if len(items) != 7 {
		t.Fatalf("len(items) = %d, want 7 (server returns 2 items per page)", len(items))
	}
}

func TestPaginateParallelStartsAtRequestedPage(t *testing.T) {
	type item struct {
		ID string `json:"id"`
	}
	var seen sync.Map
	srv := cappedPageServer(t, 6, &seen)
	defer srv.Close()
	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)
	q := url.Values{}
	q.Set("page", "3")
	items, meta, err := Paginate[item](context.Background(), c, "/api/v1/items", q, 0, 100)
	if err != nil {
		t.Fatalf("Paginate() error: %v", err)
	}
	want := []string{"p3-0", "p3-1", "p4-0", "p4-1", "p5-0", "p5-1", "p6-0", "p6-1"}
	if len(items) != len(want) {
		t.Fatalf("len(items) = %d, want %d: %+v", len(items), len(want), items)
	}
	for i, w := range want {
		if items[i].ID != w {
			Errorf := t.Errorf
			Errorf("items[%d] = %q, want %q", i, items[i].ID, w)
		}
	}
	if _, ok := seen.Load(2); ok {
		t.Errorf("page 2 was fetched, but pagination started at page 3")
	}
	if meta.RequestCount != 4 {
		t.Errorf("RequestCount = %d, want 4", meta.RequestCount)
	}
}

func TestPaginateParallelCancelWhileWaitingDoesNotHang(t *testing.T) {
	type item struct {
		ID string `json:"id"`
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var first atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := 1
		if p := r.URL.Query().Get("page"); p != "" {
			_, _ = fmt.Sscanf(p, "%d", &page)
		}
		if page == 1 && first.CompareAndSwap(false, true) {
			// Cancel after the first response is produced but before the
			// parallel fetch of later pages can deliver anything.
			cancel()
		}
		if page > 1 {
			<-r.Context().Done()
			return
		}
		w.Header().Set("Link", `</api/v1/items?per_page=2&page=2>; rel="next", </api/v1/items?per_page=2&page=6>; rel="last"`)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]item{{ID: "p1"}})
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "tok", "0.1.0", 5*time.Second, 0)
	done := make(chan error, 1)
	go func() {
		_, _, err := Paginate[item](ctx, c, "/api/v1/items", nil, 0, 100)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected cancellation error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Paginate hung after cancellation")
	}
}
