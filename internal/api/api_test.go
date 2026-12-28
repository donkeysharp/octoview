package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"octoview/internal/catalog"
	"octoview/internal/fakegithub"
	"octoview/internal/github"
	"octoview/internal/store"
)

const token = "github_pat_SECRET"

type fixture struct {
	url    string
	db     string
	fake   *fakegithub.Fake
	client *github.Client
	log    *bytes.Buffer
}

func setup(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{fake: fakegithub.New(), db: filepath.Join(t.TempDir(), "a.db"), log: &bytes.Buffer{}}
	gh := httptest.NewServer(f.fake)
	t.Cleanup(gh.Close)
	f.fake.LogBase = gh.URL
	var err error
	if f.client, err = github.New(github.Options{Token: token, Org: "acme", APIURL: gh.URL}); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(f.db, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if _, err := catalog.Sync(context.Background(), f.client, s); err != nil {
		t.Fatal(err)
	}
	f.fake.Reset()
	srv := httptest.NewServer((&Server{
		Org: "acme", GitHub: f.client, Store: s, Log: slog.New(slog.NewTextHandler(f.log, nil)),
		Static: fstest.MapFS{
			"index.html":        {Data: []byte("<title>Octoview</title>")},
			"_assets/app-1.js":  {Data: []byte("console.log(1)")},
			"_assets/sub/x.css": {Data: []byte("a{}")},
		},
	}).Handler())
	t.Cleanup(srv.Close)
	f.url = srv.URL
	return f
}

func (f *fixture) get(t *testing.T, path string) (*http.Response, string) {
	t.Helper()
	resp, err := http.Get(f.url + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body)
}

func (f *fixture) json(t *testing.T, path string, status int) map[string]any {
	t.Helper()
	resp, body := f.get(t, path)
	if resp.StatusCode != status {
		t.Fatalf("%s: status %d, want %d: %s", path, resp.StatusCode, status, body)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func (f *fixture) code(t *testing.T, path string, status int) string {
	t.Helper()
	return f.json(t, path, status)["error"].(map[string]any)["code"].(string)
}

func TestStaticFiles(t *testing.T) {
	f := setup(t)
	resp, body := f.get(t, "/_assets/app-1.js")
	if resp.StatusCode != 200 || body != "console.log(1)" || !strings.Contains(resp.Header.Get("Cache-Control"), "immutable") {
		t.Errorf("asset: %d %q", resp.StatusCode, body)
	}
	for _, path := range []string{"/", "/acme/api/blob/main/index.html", "/acme/api/tree/main/a%2Fb"} {
		resp, body = f.get(t, path)
		if resp.StatusCode != 200 || !strings.Contains(body, "Octoview") || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "script-src 'self'") {
			t.Errorf("page %s: %d %q", path, resp.StatusCode, body)
		}
	}
	for _, path := range []string{"/_assets/missing.js", "/_assets/", "/_assets/sub/"} {
		if resp, _ = f.get(t, path); resp.StatusCode != 404 {
			t.Errorf("%s: %d", path, resp.StatusCode)
		}
	}
	if c := f.code(t, "/_api/nope", 404); c != "not_found" {
		t.Error(c)
	}
}

func TestOnlyGetIsAllowed(t *testing.T) {
	f := setup(t)
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		req, _ := http.NewRequest(method, f.url+"/_api/repos/api/pulls/1", strings.NewReader("{}"))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 405 {
			t.Errorf("%s: %d", method, resp.StatusCode)
		}
	}
	if n := len(f.fake.Requests()); n != 0 {
		t.Errorf("%d requests reached GitHub", n)
	}
}

func TestUnknownRepositoryNeverReachesGitHub(t *testing.T) {
	f := setup(t)
	for _, path := range []string{"", "/refs", "/tree", "/blob", "/raw?refpath=main/a.png", "/pulls", "/pulls/1", "/pulls/1/files", "/runs", "/runs/1", "/jobs/1/logs", "/workflows"} {
		if c := f.code(t, "/_api/repos/secret"+path, 404); c != "unknown_repository" {
			t.Errorf("%s: %s", path, c)
		}
	}
	if n := len(f.fake.Requests()); n != 0 {
		t.Errorf("%d requests reached GitHub", n)
	}
}

func TestCatalogEndpoints(t *testing.T) {
	f := setup(t)
	if m := f.json(t, "/_api/meta", 200); m["org"] != "acme" || m["lastSync"] == nil {
		t.Errorf("%v", m)
	}
	_, body := f.get(t, "/_api/repos")
	var repos []store.Repo
	if err := json.Unmarshal([]byte(body), &repos); err != nil || len(repos) != 4 || repos[0].Name != "web" || repos[3].Name != "empty" {
		t.Errorf("%s", body)
	}
	if r := f.json(t, "/_api/repos/API", 200); r["name"] != "api" || r["visibility"] != "private" {
		t.Errorf("%v", r)
	}
	if n := len(f.fake.Requests()); n != 0 {
		t.Errorf("the catalog made %d GitHub requests", n)
	}
}

func TestSyncBySecondProcessIsVisible(t *testing.T) {
	f := setup(t)
	f.fake.SetRepos(fakegithub.Repo(1, "api", "private", ""), fakegithub.Repo(9, "brand-new", "private", ""))
	other, err := store.Open(f.db, "acme") // its own connection, as another process has
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err := catalog.Sync(context.Background(), f.client, other); err != nil {
		t.Fatal(err)
	}
	f.json(t, "/_api/repos/brand-new", 200)
	f.code(t, "/_api/repos/web", 404)
}

func TestRepositoryEndpoints(t *testing.T) {
	f := setup(t)
	for path, want := range map[string]string{
		"/refs":                           `"feature/login"`,
		"/tree":                           `"README.md"`,
		"/tree?refpath=feature/login/src": `"login.go"`,
		"/blob?refpath=main/main.go":      `"kind":"text"`,
		"/pulls":                          `"Add login"`,
		"/pulls?state=merged":             `"nextCursor":"24"`,
		"/pulls/40":                       `"changes_requested"`,
		"/pulls/40/commits":               `"total":3`,
		"/pulls/40/checks":                `"ci/external"`,
		"/pulls/40/files":                 `"docs/old.md"`,
		"/workflows":                      `"nightly.yml"`,
		"/runs?status=failure":            `"id":1029`,
		"/runs/1029":                      `"Run tests"`,
		"/jobs/10292":                     `"conclusion":"failure"`,
		"/jobs/10292/logs":                `"omitted":2000`,
	} {
		resp, body := f.get(t, "/_api/repos/api"+path)
		if resp.StatusCode != 200 || !strings.Contains(body, want) {
			t.Errorf("%s: %d %.200s", path, resp.StatusCode, body)
		}
	}
	for path, want := range map[string]struct {
		status int
		code   string
	}{
		"/pulls/abc":                 {404, "not_found"},
		"/pulls/999":                 {404, "not_found"},
		"/tree?refpath=main/main.go": {409, "is_file"},
		"/blob?refpath=main/docs":    {409, "is_directory"},
		"/jobs/10302/logs":           {409, "log_not_ready"},
	} {
		if c := f.code(t, "/_api/repos/api"+path, want.status); c != want.code {
			t.Errorf("%s: %s", path, c)
		}
	}
	if c := f.code(t, "/_api/repos/empty/tree", 409); c != "empty_repository" {
		t.Error(c)
	}
}

func TestRawServesOnlyImages(t *testing.T) {
	f := setup(t)
	for path, media := range map[string]string{"main/docs/logo.png": "image/png", "main/assets/icon.svg": "image/svg+xml"} {
		resp, body := f.get(t, "/_api/repos/api/raw?refpath="+path)
		h := resp.Header
		if resp.StatusCode != 200 || body == "" || h.Get("Content-Type") != media ||
			h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") != rawPolicy {
			t.Errorf("%s: %d %v", path, resp.StatusCode, h)
		}
	}
	for _, path := range []string{"main/assets/page.html", "main/main.go", "main/assets/data.bin"} {
		f.code(t, "/_api/repos/api/raw?refpath="+path, 415)
	}
}

func TestResolveEndpoint(t *testing.T) {
	f := setup(t)
	at := func(raw string) string { return "/_api/resolve?url=" + url.QueryEscape(raw) }
	if r := f.json(t, at("github.com/acme/API/pull/40/files"), 200); r["path"] != "/acme/api/pull/40/files" {
		t.Errorf("%v", r)
	}
	for raw, want := range map[string]struct {
		status int
		code   string
	}{
		"nonsense":                         {422, "not_github"},
		"https://github.com/other/x":       {422, "other_organization"},
		"https://github.com/acme/unknown":  {404, "unknown_repository"},
		"https://github.com/acme/api/wiki": {422, "unsupported_page"},
	} {
		if c := f.code(t, at(raw), want.status); c != want.code {
			t.Errorf("%s: %s", raw, c)
		}
	}
}

func TestFailuresAreReportedWithoutTheToken(t *testing.T) {
	f := setup(t)
	bodies := ""
	for status, code := range map[int]string{401: "token_invalid", 403: "permission_denied", 500: "github_unavailable"} {
		f.fake.Override(fmt.Sprintf("/repos/acme/api/pulls/%d", status), func(w http.ResponseWriter, _ *http.Request) {
			fakegithub.Fail(w, status, "failed")
		})
		resp, body := f.get(t, fmt.Sprintf("/_api/repos/api/pulls/%d", status))
		if !strings.Contains(body, code) || resp.StatusCode < 400 {
			t.Errorf("%d: %s", status, body)
		}
		bodies += body + fmt.Sprint(resp.Header)
	}
	f.fake.Override("/repos/acme/api/pulls/7", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "60")
		fakegithub.Fail(w, 429, "slow down")
	})
	if e := f.json(t, "/_api/repos/api/pulls/7", 429)["error"].(map[string]any); e["code"] != "rate_limited" || e["resetAt"] == nil {
		t.Errorf("%v", e)
	}
	f.json(t, "/_api/meta", 200) // the main page still works
	if f.log.Len() == 0 {
		t.Error("failures were not logged")
	}
	if strings.Contains(f.log.String(), "SECRET") || strings.Contains(bodies, "SECRET") {
		t.Error("the token leaked")
	}
}
