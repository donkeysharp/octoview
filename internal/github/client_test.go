package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"octoview/internal/fakegithub"
)

const token = "github_pat_SECRET"

var ctx = context.Background()

type fixture struct {
	*Client
	fake *fakegithub.Fake
	logs *fakegithub.Fake // plays the storage host
	mu   sync.Mutex
	time time.Time
}

func (f *fixture) now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.time
}

func (f *fixture) advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.time = f.time.Add(d)
}

func setup(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{fake: fakegithub.New(), logs: fakegithub.New(), time: time.Now()}
	api, logs := httptest.NewServer(f.fake), httptest.NewServer(f.logs)
	t.Cleanup(api.Close)
	t.Cleanup(logs.Close)
	f.fake.LogBase = logs.URL
	c, err := New(Options{Token: token, Org: "acme", APIURL: api.URL, Now: f.now})
	if err != nil {
		t.Fatal(err)
	}
	f.Client = c
	return f
}

func wantCode(t *testing.T, err error, code string) *Error {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) || e.Code != code {
		t.Fatalf("got %v, want code %s", err, code)
	}
	return e
}

func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func TestOnlyReadsAreSent(t *testing.T) {
	f := setup(t)
	must(f.ListRepos(ctx))(t)
	must(f.Refs(ctx, "api"))(t)
	must(f.Directory(ctx, "api", "main", ""))(t)
	must(f.File(ctx, "api", "main", "main/main.go"))(t)
	must(f.Pulls(ctx, "api", "open", "", ""))(t)
	must(f.Pull(ctx, "api", 40))(t)
	must(f.PullCommits(ctx, "api", 40))(t)
	must(f.PullFiles(ctx, "api", 40))(t)
	must(f.PullChecks(ctx, "api", 40))(t)
	must(f.Workflows(ctx, "api"))(t)
	must(f.Runs(ctx, "api", RunFilter{Page: 1}))(t)
	must(f.Run(ctx, "api", fakegithub.FailedRun))(t)
	must(f.Logs(ctx, "api", fakegithub.FailedJob))(t)
	for _, r := range f.fake.Requests() {
		if r.Method != "GET" && (r.Method != "POST" || r.Path != "/graphql") {
			t.Errorf("sent %s %s", r.Method, r.Path)
		}
		if r.Authorization != "Bearer "+token {
			t.Errorf("%s sent without the token", r.Path)
		}
	}
	// The transport itself refuses writes.
	if _, err := f.gh.Repositories.Delete(ctx, "acme", "api"); err == nil {
		t.Error("a DELETE was allowed")
	}
}

func TestTokenIsNotSentToOtherHosts(t *testing.T) {
	f := setup(t)
	log := must(f.Logs(ctx, "api", 10291))(t)
	if len(log.Lines) != 2 || !strings.HasSuffix(log.Lines[1], "ok\x1b[0m") || strings.HasPrefix(log.Lines[0], "\uFEFF") {
		t.Fatalf("log: %q", log.Lines)
	}
	reqs := f.logs.Requests()
	if len(reqs) != 1 || reqs[0].Authorization != "" {
		t.Fatalf("storage host received %+v", reqs)
	}
	// Redirects followed by the API client are covered too.
	f.fake.Override("/repos/acme/api/pulls/1", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, f.fake.LogBase+"/logs/1", http.StatusMovedPermanently)
	})
	f.Pull(ctx, "api", 1)
	for _, r := range f.logs.Requests() {
		if r.Authorization != "" {
			t.Fatal("token sent to a redirect target")
		}
	}
}

func TestErrorCodes(t *testing.T) {
	const path = "/repos/acme/api/pulls/1"
	fail := func(status int, message string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { fakegithub.Fail(w, status, message) }
	}
	for _, tc := range []struct {
		status int
		code   string
	}{
		{401, CodeTokenInvalid}, {403, CodePermissionDenied}, {404, CodeNotFound},
		{500, CodeUnavailable}, {503, CodeUnavailable},
	} {
		f := setup(t)
		f.fake.Override(path, fail(tc.status, "Resource not accessible by personal access token"))
		_, err := f.Pull(ctx, "api", 1)
		wantCode(t, err, tc.code)
		if strings.Contains(err.Error(), token) {
			t.Error("token in error")
		}
	}
	c := must(New(Options{Token: token, Org: "acme", APIURL: "http://127.0.0.1:1"}))(t)
	_, err := c.Pull(ctx, "api", 1)
	wantCode(t, err, CodeUnavailable)
	if strings.Contains(err.Error(), token) {
		t.Error("token in error")
	}
}

func TestGraphQLErrorCodes(t *testing.T) {
	for typ, code := range map[string]string{
		"FORBIDDEN": CodePermissionDenied, "NOT_FOUND": CodeNotFound, "RATE_LIMITED": CodeRateLimited, "OTHER": CodeUnavailable,
	} {
		f := setup(t)
		f.fake.Override("/graphql", func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprintf(w, `{"data":null,"errors":[{"type":%q,"message":"m"}]}`, typ)
		})
		_, err := f.Pulls(ctx, "api", "open", "", "")
		wantCode(t, err, code)
	}
}

func TestRateLimitStopsRequestsUntilReset(t *testing.T) {
	for name, headers := range map[string]func(reset time.Time) map[string]string{
		"primary": func(reset time.Time) map[string]string {
			return map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": strconv.FormatInt(reset.Unix(), 10)}
		},
		"retry after": func(time.Time) map[string]string { return map[string]string{"Retry-After": "600"} },
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			reset := f.now().Add(10 * time.Minute)
			f.fake.Override("/repos/acme/api/pulls/1", func(w http.ResponseWriter, _ *http.Request) {
				for k, v := range headers(reset) {
					w.Header().Set(k, v)
				}
				fakegithub.Fail(w, 403, "limited")
			})
			_, err := f.Pull(ctx, "api", 1)
			e := wantCode(t, err, CodeRateLimited)
			if e.ResetAt == nil || e.ResetAt.Sub(reset).Abs() > 2*time.Second {
				t.Fatalf("reset %v, want %v", e.ResetAt, reset)
			}
			f.fake.Reset()
			_, err = f.Pull(ctx, "api", 2)
			wantCode(t, err, CodeRateLimited)
			_, err = f.Pulls(ctx, "api", "open", "", "")
			wantCode(t, err, CodeRateLimited)
			if n := len(f.fake.Requests()); n != 0 {
				t.Fatalf("%d requests while limited", n)
			}
			f.advance(11 * time.Minute)
			must(f.Pull(ctx, "api", 2))(t)
		})
	}
}

func TestCachingAndRevalidation(t *testing.T) {
	f := setup(t)
	must(f.Pull(ctx, "api", 40))(t)
	f.fake.Reset()
	must(f.Pull(ctx, "api", 40))(t)
	if n := len(f.fake.Requests()); n != 0 {
		t.Fatalf("second view made %d requests", n)
	}
	f.advance(61 * time.Second)
	must(f.Pull(ctx, "api", 40))(t)
	reqs := f.fake.Requests()
	if len(reqs) == 0 {
		t.Fatal("data older than 60 seconds was served")
	}
	for _, r := range reqs {
		if r.Status != http.StatusNotModified {
			t.Errorf("%s answered %d, want a free 304", r.Path, r.Status)
		}
	}
}

func TestCreatedRepoListIsNeverCached(t *testing.T) {
	f := setup(t)
	must(f.ListRepos(ctx))(t)
	f.fake.SetRepos(fakegithub.Repo(9, "new", "private", ""))
	if repos := must(f.ListRepos(ctx))(t); len(repos) != 1 || repos[0].Name != "new" {
		t.Fatalf("%+v", repos)
	}
}
