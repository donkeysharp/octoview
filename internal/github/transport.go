package github

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"octoview/internal/cache"
)

const maxResponse = 64 << 20

type ttlKey struct{}

// withTTL allows responses to requests made with ctx to be cached.
func withTTL(ctx context.Context, ttl time.Duration) context.Context {
	return context.WithValue(ctx, ttlKey{}, ttl)
}

// gate blocks requests while GitHub is rate limiting the token.
type gate struct {
	mu    sync.Mutex
	until time.Time
	now   func() time.Time
}

func (g *gate) check() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.now().Before(g.until) {
		return rateLimited(g.until)
	}
	return nil
}

func (g *gate) closeUntil(t time.Time) *Error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if t.After(g.until) {
		g.until = t
	}
	return rateLimited(g.until)
}

// observe closes the gate if the response reports a rate limit.
func (g *gate) observe(status int, h http.Header, body []byte) *Error {
	if status != http.StatusForbidden && status != http.StatusTooManyRequests {
		return nil
	}
	if s, err := strconv.Atoi(h.Get("Retry-After")); err == nil {
		return g.closeUntil(g.now().Add(time.Duration(s) * time.Second))
	}
	if h.Get("X-RateLimit-Remaining") == "0" {
		return g.closeUntil(g.resetTime(h))
	}
	if status == http.StatusTooManyRequests || bytes.Contains(bytes.ToLower(body), []byte("secondary rate limit")) {
		return g.closeUntil(g.now().Add(time.Minute))
	}
	return nil
}

func (g *gate) resetTime(h http.Header) time.Time {
	if unix, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil {
		if t := time.Unix(unix, 0); t.After(g.now()) {
			return t
		}
	}
	return g.now().Add(time.Minute)
}

type response struct {
	status int
	header http.Header
	body   []byte
}

// transport adds the token, enforces read-only use and the rate limit gate,
// and caches GET responses.
type transport struct {
	base  http.RoundTripper
	host  string
	token string
	cache *cache.Cache
	gate  *gate
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet && (req.Method != http.MethodPost || !strings.HasSuffix(req.URL.Path, "/graphql")) {
		return nil, errors.New("refusing to send a request that is not read-only")
	}
	ttl, cacheable := req.Context().Value(ttlKey{}).(time.Duration)
	if !cacheable || req.Method != http.MethodGet {
		r, err := t.send(req, "")
		if err != nil {
			return nil, err
		}
		return r.toHTTP(req), nil
	}
	key := "http:" + req.Header.Get("Accept") + " " + req.URL.String()
	entry, err := t.cache.Do(req.Context(), key, ttl, func(ctx context.Context, prev *cache.Entry) (cache.Entry, error) {
		etag := ""
		if prev != nil {
			etag = prev.ETag
		}
		r, err := t.send(req.Clone(ctx), etag)
		if err != nil {
			return cache.Entry{}, err
		}
		if r.status == http.StatusNotModified && prev != nil {
			return *prev, nil
		}
		return cache.Entry{
			Value:   r,
			Size:    int64(len(r.body)) + 1024, // headers and bookkeeping
			ETag:    r.header.Get("ETag"),
			NoStore: r.status != http.StatusOK,
		}, nil
	})
	if err != nil {
		return nil, err
	}
	return entry.Value.(*response).toHTTP(req), nil
}

func (t *transport) send(req *http.Request, etag string) (*response, error) {
	if err := t.gate.check(); err != nil {
		return nil, err
	}
	req = req.Clone(req.Context())
	req.Header.Del("Authorization")
	if req.URL.Host == t.host { // never to a redirect target elsewhere
		req.Header.Set("Authorization", "Bearer "+t.token)
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxResponse {
		return nil, errors.New("response from GitHub is too large")
	}
	if limited := t.gate.observe(resp.StatusCode, resp.Header, body); limited != nil {
		return nil, limited
	}
	return &response{resp.StatusCode, resp.Header, body}, nil
}

func (r *response) toHTTP(req *http.Request) *http.Response {
	return &http.Response{
		StatusCode:    r.status,
		Status:        http.StatusText(r.status),
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        r.header.Clone(),
		Body:          io.NopCloser(bytes.NewReader(r.body)),
		ContentLength: int64(len(r.body)),
		Request:       req,
	}
}

func hostOf(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", errors.New("invalid GitHub API URL")
	}
	return u.Host, nil
}
