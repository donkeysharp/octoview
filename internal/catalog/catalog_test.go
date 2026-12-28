package catalog

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"octoview/internal/fakegithub"
	"octoview/internal/github"
	"octoview/internal/store"
)

var ctx = context.Background()

func setup(t *testing.T) (*fakegithub.Fake, *github.Client, *store.Store) {
	t.Helper()
	fake := fakegithub.New()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	client, err := github.New(github.Options{Token: "t", Org: "acme", APIURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	return fake, client, openStore(t, filepath.Join(t.TempDir(), "a.db"), "acme")
}

func openStore(t *testing.T, path, org string) *store.Store {
	t.Helper()
	s, err := store.Open(path, org)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func repos(n int) []map[string]any {
	out := make([]map[string]any, n)
	for i := range out {
		out[i] = fakegithub.Repo(i+1, fmt.Sprintf("repo-%d", i+1), "private", "2026-12-01T00:00:00Z")
	}
	return out
}

func TestSyncReadsAllPagesAndCounts(t *testing.T) {
	fake, client, s := setup(t)
	fake.SetRepos(repos(250)...)
	counts, err := Sync(ctx, client, s)
	if err != nil || counts != (store.Counts{Added: 250}) {
		t.Fatalf("%+v %v", counts, err)
	}
	// The last one is removed and the first one renamed.
	next := repos(249)
	next[0]["name"] = "renamed"
	fake.SetRepos(next...)
	counts, err = Sync(ctx, client, s)
	if err != nil || counts != (store.Counts{Updated: 1, Removed: 1}) {
		t.Fatalf("%+v %v", counts, err)
	}
	if _, err := s.Get(ctx, "repo-1"); err == nil {
		t.Error("old name still listed")
	}
	if _, err := s.Get(ctx, "renamed"); err != nil {
		t.Error("new name missing")
	}
}

func TestFailureOnSecondPageKeepsOldList(t *testing.T) {
	fake, client, s := setup(t)
	if _, err := Sync(ctx, client, s); err != nil {
		t.Fatal(err)
	}
	before, _ := s.LastSync(ctx)
	fake.Override("/orgs/acme/repos", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "2" {
			fakegithub.Fail(w, 500, "boom")
			return
		}
		w.Header().Set("Link", `<http://x/?page=2>; rel="next", <http://x/?page=2>; rel="last"`)
		w.Write([]byte(`[{"id":99,"name":"partial"}]`))
	})
	if _, err := Sync(ctx, client, s); err == nil {
		t.Fatal("expected an error")
	}
	list, _ := s.List(ctx)
	after, _ := s.LastSync(ctx)
	if len(list) != 4 || !before.Equal(*after) {
		t.Fatalf("%d repositories, synced %v", len(list), after)
	}
}

func TestEnsureSynced(t *testing.T) {
	fake, client, _ := setup(t)
	path := filepath.Join(t.TempDir(), "b.db")
	s := openStore(t, path, "acme")

	fake.Override("/orgs/acme/repos", func(w http.ResponseWriter, _ *http.Request) { fakegithub.Fail(w, 401, "Bad credentials") })
	if did, _, err := EnsureSynced(ctx, client, s); did || err == nil || !strings.Contains(err.Error(), "token") {
		t.Fatalf("failed first sync: %v %v", did, err)
	}
	fake.Override("/orgs/acme/repos", nil)
	if did, counts, err := EnsureSynced(ctx, client, s); !did || err != nil || counts.Added != 4 {
		t.Fatalf("first start: %v %+v %v", did, counts, err)
	}
	fake.Reset()
	if did, _, err := EnsureSynced(ctx, client, s); did || err != nil || len(fake.Requests()) != 0 {
		t.Fatalf("later start: %v %v", did, err)
	}
	// The same database, used for another organization.
	other := openStore(t, path, "globex")
	if did, _, err := EnsureSynced(ctx, client, other); !did || err != nil {
		t.Fatalf("changed organization: %v %v", did, err)
	}
}
