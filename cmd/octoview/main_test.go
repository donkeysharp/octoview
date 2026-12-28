package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"octoview/internal/config"
	"octoview/internal/fakegithub"
)

const token = "github_pat_SECRET"

type buffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *buffer) Write(p []byte) (int, error) { b.mu.Lock(); defer b.mu.Unlock(); return b.b.Write(p) }
func (b *buffer) String() string              { b.mu.Lock(); defer b.mu.Unlock(); return b.b.String() }

func setup(t *testing.T) *fakegithub.Fake {
	t.Helper()
	t.Chdir(t.TempDir()) // away from the real .env
	for _, name := range config.Vars {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
	fake := fakegithub.New()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	t.Setenv(config.EnvToken, token)
	t.Setenv(config.EnvOrg, "acme")
	t.Setenv(config.EnvAddr, "127.0.0.1:0")
	t.Setenv(config.EnvAPIURL, srv.URL)
	return fake
}

func command(args ...string) (int, string, string) {
	var out, err buffer
	code := run(context.Background(), args, &out, &err)
	return code, out.String(), err.String()
}

func TestUsage(t *testing.T) {
	if code, _, stderr := command(); code != 2 || !strings.Contains(stderr, "serve") || !strings.Contains(stderr, "sync") {
		t.Errorf("%d %s", code, stderr)
	}
	if code, _, _ := command("nope"); code != 2 {
		t.Error(code)
	}
}

func TestMissingSetting(t *testing.T) {
	setup(t)
	os.Unsetenv(config.EnvToken)
	for _, cmd := range []string{"serve", "sync"} {
		if code, _, stderr := command(cmd); code != 1 || !strings.Contains(stderr, config.EnvToken) {
			t.Errorf("%s: %d %s", cmd, code, stderr)
		}
	}
}

func TestSyncCommand(t *testing.T) {
	fake := setup(t)
	if code, out, stderr := command("sync"); code != 0 || out != "Synced acme: 4 added, 0 updated, 0 removed\n" {
		t.Errorf("%d %q %q", code, out, stderr)
	}
	fake.SetRepos()
	if code, _, stderr := command("sync"); code != 0 || !strings.Contains(stderr, "approval") {
		t.Errorf("empty catalog: %d %q", code, stderr)
	}
	fake.Override("/orgs/acme/repos", func(w http.ResponseWriter, _ *http.Request) { fakegithub.Fail(w, 500, "x") })
	if code, _, stderr := command("sync"); code != 1 || !strings.Contains(stderr, "unavailable") || strings.Contains(stderr, token) {
		t.Errorf("%d %q", code, stderr)
	}
}

func startServer(t *testing.T) (string, *buffer) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var out, stderr buffer
	done := make(chan int, 1)
	go func() { done <- run(ctx, []string{"serve"}, &out, &stderr) }()
	t.Cleanup(func() {
		cancel()
		if code := <-done; code != 0 {
			t.Errorf("serve exited with %d: %s", code, stderr.String())
		}
	})
	address := regexp.MustCompile(`address=http://(\S+)`)
	for range 500 {
		if m := address.FindStringSubmatch(stderr.String()); m != nil {
			return m[1], &stderr
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("not ready: %s", stderr.String())
	return "", nil
}

func TestServeSyncsOnceAndSeesLaterSyncs(t *testing.T) {
	fake := setup(t)
	addr, stderr := startServer(t)
	if !strings.Contains(stderr.String(), "first sync done") || strings.Contains(stderr.String(), "no login") {
		t.Error(stderr.String())
	}
	fake.SetRepos(fakegithub.Repo(5, "later", "private", ""))
	if code, _, e := command("sync"); code != 0 {
		t.Fatal(e)
	}
	resp, err := http.Get("http://" + addr + "/_api/repos/later")
	if err != nil || resp.StatusCode != 200 {
		t.Fatal(resp, err)
	}
	resp.Body.Close()
}

func TestServeWarnsWhenReachable(t *testing.T) {
	setup(t)
	t.Setenv(config.EnvAddr, "0.0.0.0:0")
	if _, stderr := startServer(t); !strings.Contains(stderr.String(), "no login") {
		t.Error(stderr.String())
	}
}

func TestServeFailsWhenFirstSyncFails(t *testing.T) {
	fake := setup(t)
	fake.Override("/orgs/acme/repos", func(w http.ResponseWriter, _ *http.Request) { fakegithub.Fail(w, 401, "x") })
	if code, _, stderr := command("serve"); code != 1 || !strings.Contains(stderr, "token") || strings.Contains(stderr, token) {
		t.Errorf("%d %s", code, stderr)
	}
}
