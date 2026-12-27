package oauth

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

type Transport struct {
	Origin  *url.URL
	Token   string
	Refresh func(context.Context) (string, error)
	Base    http.RoundTripper

	mu         sync.Mutex
	attempted  bool
	refreshCh  chan struct{}
	refreshErr error
}

func (t *Transport) String() string { return "OAuth transport (credentials redacted)" }

func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !strings.EqualFold(req.URL.Scheme, t.Origin.Scheme) || !strings.EqualFold(req.URL.Host, t.Origin.Host) {
		return nil, fmt.Errorf("OAuth request blocked: URL must match the configured Canvas origin")
	}
	t.mu.Lock()
	sentToken := t.Token
	t.mu.Unlock()

	first := req.Clone(req.Context())
	first.Header.Set("Authorization", "Bearer "+sentToken)
	resp, err := t.Base.RoundTrip(first)
	if err != nil || resp.StatusCode != http.StatusUnauthorized || t.Refresh == nil {
		return resp, err
	}
	if req.Body != nil && req.GetBody == nil {
		return resp, nil
	}

	t.mu.Lock()
	if sentToken != t.Token {
		token := t.Token
		t.mu.Unlock()
		resp.Body.Close()
		return t.replay(req, token)
	}
	if t.attempted {
		if t.refreshCh == nil {
			t.mu.Unlock()
			return resp, nil
		}
		ch := t.refreshCh
		t.mu.Unlock()
		<-ch
		t.mu.Lock()
		err := t.refreshErr
		token := t.Token
		t.mu.Unlock()
		if err != nil {
			return resp, nil
		}
		resp.Body.Close()
		return t.replay(req, token)
	}

	t.attempted = true
	ch := make(chan struct{})
	t.refreshCh = ch
	t.mu.Unlock()

	resp.Body.Close()
	token, err := t.Refresh(req.Context())

	t.mu.Lock()
	if err == nil {
		t.Token = token
	}
	t.refreshErr = err
	close(ch)
	t.refreshCh = nil
	t.mu.Unlock()

	if err != nil {
		return nil, err
	}
	return t.replay(req, token)
}

func (t *Transport) replay(req *http.Request, token string) (*http.Response, error) {
	retry := req.Clone(req.Context())
	retry.Header.Set("Authorization", "Bearer "+token)
	if req.GetBody != nil {
		body, err := req.GetBody()
		if err != nil {
			return nil, fmt.Errorf("OAuth request body could not be replayed")
		}
		retry.Body = body
	}
	return t.Base.RoundTrip(retry)
}
