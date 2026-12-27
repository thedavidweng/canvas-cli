package canvas

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Client is the HTTP client for the Canvas API.
type Client struct {
	httpClient       *http.Client
	cookieHTTPClient *http.Client
	baseURL          string
	baseHost         hostKey
	token            string
	cookie           string
	csrfToken        string
	csrfCached       string
	csrfMu           sync.Mutex // guards csrfCached
	userAgent        string
	version          string
	retries          int
}

// NewClient creates a new Canvas API client.
func NewClient(baseURL, token, version string, timeout time.Duration, retries int) *Client {
	trimmed := strings.TrimRight(baseURL, "/")
	if retries < 0 {
		retries = 0
	}
	var baseHost hostKey
	if parsed, err := url.Parse(trimmed); err == nil {
		baseHost = newHostKey(parsed)
	}
	transport := newCanvasTransport()
	hc := &http.Client{Transport: transport, Timeout: timeout}
	c := &Client{
		httpClient: hc,
		baseURL:    trimmed,
		baseHost:   baseHost,
		token:      token,
		userAgent:  "canvas-cli/" + version + " (+https://github.com/thedavidweng/canvas-cli)",
		version:    version,
		retries:    retries,
	}
	c.cookieHTTPClient = c.newCookieHTTPClient(hc)
	return c
}

func newCanvasTransport() *http.Transport {
	var transport *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = base.Clone()
	} else {
		transport = &http.Transport{Proxy: http.ProxyFromEnvironment}
	}
	transport.MaxIdleConns = 100
	transport.MaxIdleConnsPerHost = 16
	transport.IdleConnTimeout = 90 * time.Second
	transport.ForceAttemptHTTP2 = true
	return transport
}

// WithCookie sets cookie-based authentication on the client. If token is also
// set (via NewClient), token auth takes precedence. csrfToken may be empty;
// the client will attempt to cache it from response headers.
func (c *Client) WithCookie(cookie, csrfToken string) *Client {
	c.cookie = cookie
	c.csrfToken = csrfToken
	return c
}

// SetHTTPClient replaces the underlying HTTP client. This is useful for
// configuring custom redirect policies (e.g., for file uploads).
func (c *Client) SetHTTPClient(hc *http.Client) {
	c.httpClient = hc
	c.cookieHTTPClient = c.newCookieHTTPClient(hc)
}

func (c *Client) newCookieHTTPClient(hc *http.Client) *http.Client {
	return &http.Client{
		Transport:     hc.Transport,
		CheckRedirect: c.composeCookieRedirectPolicy(hc.CheckRedirect),
		Jar:           hc.Jar,
		Timeout:       hc.Timeout,
	}
}

func (c *Client) composeCookieRedirectPolicy(next func(*http.Request, []*http.Request) error) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if err := c.cookieAuthRedirectPolicy(req, via); err != nil {
			return err
		}
		if next != nil {
			return next(req, via)
		}
		return nil
	}
}

// Do executes an HTTP request with automatic retry for transient failures.
func (c *Client) Do(ctx context.Context, method, path string, query url.Values, body io.Reader) (*http.Response, error) {
	return c.DoWithHeaders(ctx, method, path, query, body, nil)
}

// DoWithHeaders executes an HTTP request with custom headers and automatic retry.
func (c *Client) DoWithHeaders(ctx context.Context, method, path string, query url.Values, body io.Reader, headers http.Header) (*http.Response, error) {
	return c.doWithRetry(ctx, method, path, query, body, c.retries, headers)
}

// doWithRetry executes the request with retry logic for 429, 403-rate-limit, and 5xx.
func (c *Client) doWithRetry(ctx context.Context, method, path string, query url.Values, body io.Reader, maxRetries int, headers http.Header) (*http.Response, error) {
	var lastResp *http.Response

	for attempt := 0; attempt <= maxRetries; attempt++ {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		resp, err := c.doOnce(ctx, method, path, query, body, headers)
		if err != nil {
			return nil, err
		}

		lastResp = resp

		retry, delay := ShouldRetry(resp, attempt, maxRetries)
		if !retry {
			return resp, nil
		}

		resp.Body.Close()

		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}

	return lastResp, nil
}

// doOnce executes a single HTTP request with default Canvas headers (no retry).
func (c *Client) doOnce(ctx context.Context, method, path string, query url.Values, body io.Reader, headers http.Header) (*http.Response, error) {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}

	fullURL := c.baseURL + path
	if query != nil {
		fullURL += "?" + query.Encode()
	}

	req, err := http.NewRequestWithContext(ctx, method, fullURL, body)
	if err != nil {
		return nil, err
	}

	if err := c.applyAuth(req, method, true); err != nil {
		return nil, err
	}
	applyCustomHeaders(req, headers)

	resp, err := c.doRequest(req)
	if err != nil {
		return nil, err
	}
	c.cacheCSRF(resp)
	return resp, nil
}

// DoURL executes a request to an absolute URL (for pagination next links
// and upload redirects). No base URL prepending.
// Auth headers are only sent when the URL host matches the configured base URL host.
func (c *Client) DoURL(ctx context.Context, method, absoluteURL string, body io.Reader) (*http.Response, error) {
	return c.DoURLWithHeaders(ctx, method, absoluteURL, body, nil)
}

// DoURLWithHeaders is like DoURL but also applies custom headers.
func (c *Client) DoURLWithHeaders(ctx context.Context, method, absoluteURL string, body io.Reader, headers http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, absoluteURL, body)
	if err != nil {
		return nil, err
	}

	// Only send auth headers to the same host as the configured base URL.
	sendAuth := c.hostMatches(req.URL)
	if err := c.applyAuth(req, method, sendAuth); err != nil {
		return nil, err
	}
	applyCustomHeaders(req, headers)

	resp, err := c.doRequest(req)
	if err != nil {
		return nil, err
	}
	c.cacheCSRF(resp)
	return resp, nil
}

// applyAuth sets auth headers (token or cookie), CSRF token for unsafe methods
// under cookie auth, and the standard User-Agent / Accept headers.
// When sendAuth is false, no auth or CSRF headers are added (used for
// cross-origin DoURL requests).
func (c *Client) applyAuth(req *http.Request, method string, sendAuth bool) error {
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "application/json+canvas-string-ids")

	if !sendAuth {
		return nil
	}

	// Auth header: token takes precedence over cookie.
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	} else if c.cookie != "" {
		req.Header.Set("Cookie", c.cookie)
	}

	// CSRF header for unsafe methods when using cookie auth.
	if c.cookie != "" && c.token == "" && isUnsafeMethod(method) {
		csrf := c.csrfToken
		if csrf == "" {
			c.csrfMu.Lock()
			csrf = c.csrfCached
			c.csrfMu.Unlock()
		}
		if csrf == "" {
			return fmt.Errorf("csrf token required for mutation with cookie auth")
		}
		req.Header.Set("X-CSRF-Token", csrf)
	}

	return nil
}

// applyCustomHeaders merges caller-supplied headers onto the request,
// overriding defaults.
func applyCustomHeaders(req *http.Request, headers http.Header) {
	for k, vals := range headers {
		for _, v := range vals {
			req.Header.Set(k, v)
		}
	}
}

// doRequest sends req through the appropriate HTTP client. Cookie auth uses a
// client whose credential-stripping redirect policy is installed once.
func (c *Client) doRequest(req *http.Request) (*http.Response, error) {
	hc := c.httpClient
	if c.cookie != "" && c.token == "" {
		hc = c.cookieHTTPClient
	}

	resp, err := hc.Do(req)
	if err != nil {
		if csErr, ok := errors.AsType[*CookieSessionExpiredError](err); ok {
			return nil, csErr
		}
		return nil, err
	}
	return resp, nil
}

// cookieAuthRedirectPolicy is the per-request redirect policy used under
// cookie auth. It detects session-expiry redirects, blocks redirects on
// unsafe methods, and strips credentials from cross-origin redirects.
func (c *Client) cookieAuthRedirectPolicy(redirectReq *http.Request, via []*http.Request) error {
	if isAuthRedirect(redirectReq.URL.String()) {
		return &CookieSessionExpiredError{Location: redirectReq.URL.String()}
	}
	if len(via) > 0 && isUnsafeMethod(via[0].Method) {
		return http.ErrUseLastResponse
	}
	redirectReq.Header.Del("Cookie")
	redirectReq.Header.Del("Authorization")
	redirectReq.Header.Del("X-CSRF-Token")
	return nil
}

// cacheCSRF stores the X-CSRF-Token from a response header for later
// cookie-auth mutations.
func (c *Client) cacheCSRF(resp *http.Response) {
	if csrf := resp.Header.Get("X-CSRF-Token"); csrf != "" {
		c.csrfMu.Lock()
		c.csrfCached = csrf
		c.csrfMu.Unlock()
	}
}

// isUnsafeMethod returns true for HTTP methods that can modify state.
func isUnsafeMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

type hostKey struct {
	scheme   string
	hostname string
	port     string
}

func newHostKey(u *url.URL) hostKey {
	if u == nil {
		return hostKey{}
	}
	port := u.Port()
	if port == "" {
		switch strings.ToLower(u.Scheme) {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	return hostKey{scheme: strings.ToLower(u.Scheme), hostname: strings.ToLower(u.Hostname()), port: port}
}

func (h hostKey) matches(u *url.URL) bool {
	other := newHostKey(u)
	return h.hostname != "" && other.hostname != "" && h == other
}

func (c *Client) hostMatches(u *url.URL) bool {
	return c.baseHost.matches(u)
}
