package resolve

import (
	"errors"
	"strings"
	"testing"
)

func lookup(name string) (string, bool) {
	for _, known := range []string{"api", "my.repo"} {
		if strings.EqualFold(name, known) {
			return known, true
		}
	}
	return "", false
}

func TestResolve(t *testing.T) {
	for in, want := range map[string]string{
		// accepted forms
		"https://github.com/acme/api":         "/acme/api",
		"  https://github.com/acme/api/  ":    "/acme/api",
		"github.com/acme/api":                 "/acme/api",
		"http://www.github.com/ACME/Api":      "/acme/api",
		"HTTPS://GitHub.com/acme/api?tab=x#y": "/acme/api",
		// clone URLs
		"https://github.com/acme/api.git":       "/acme/api",
		"git@github.com:acme/api.git":           "/acme/api",
		"ssh://git@github.com/acme/my.repo.git": "/acme/my.repo",
		// directories and files
		"https://github.com/acme/api/tree/main/docs":               "/acme/api/tree/main/docs",
		"https://github.com/acme/api/tree/feature/login/src":       "/acme/api/tree/feature/login/src",
		"https://github.com/acme/api/blob/main/main.go":            "/acme/api/blob/main/main.go",
		"https://github.com/acme/api/blob/main/main.go#L10":        "/acme/api/blob/main/main.go#L10",
		"https://github.com/acme/api/blob/main/main.go#L10-L20":    "/acme/api/blob/main/main.go#L10-L20",
		"https://github.com/acme/api/blob/main/a.go#L1C2-L3C4":     "/acme/api/blob/main/a.go#L1-L3",
		"https://github.com/acme/api/blob/main/a%20b%23c.md?raw=1": "/acme/api/blob/main/a%20b%23c.md",
		// pull requests
		"https://github.com/acme/api/pulls":                         "/acme/api/pulls",
		"https://github.com/acme/api/pull/12":                       "/acme/api/pull/12",
		"https://github.com/acme/api/pull/12#issuecomment-1":        "/acme/api/pull/12",
		"https://github.com/acme/api/pull/12/commits":               "/acme/api/pull/12/commits",
		"https://github.com/acme/api/pull/12/commits/abc":           "/acme/api/pull/12/commits",
		"https://github.com/acme/api/pull/12/checks?check_run_id=1": "/acme/api/pull/12/checks",
		"https://github.com/acme/api/pull/12/files#diff-1":          "/acme/api/pull/12/files",
		"https://github.com/acme/api/pull/12/changes":               "/acme/api/pull/12/files",
		// pipelines
		"https://github.com/acme/api/actions":                    "/acme/api/actions",
		"https://github.com/acme/api/actions/workflows/ci.yml":   "/acme/api/actions?workflow=ci.yml",
		"https://github.com/acme/api/actions/runs/99":            "/acme/api/actions/runs/99",
		"https://github.com/acme/api/actions/runs/99/attempts/2": "/acme/api/actions/runs/99",
		"https://github.com/acme/api/actions/runs/99/job/7?pr=1": "/acme/api/actions/runs/99/job/7",
		// organization
		"https://github.com/acme":                   "/",
		"https://github.com/orgs/acme/repositories": "/",
	} {
		if got, err := Resolve(in, "acme", lookup); err != nil || got != want {
			t.Errorf("%s: got %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestResolveErrors(t *testing.T) {
	for in, code := range map[string]string{
		"":                                      CodeNotGitHub,
		"hello":                                 CodeNotGitHub,
		"https://gitlab.com/acme/api":           CodeNotGitHub,
		"https://github.com.evil.com/acme/a":    CodeNotGitHub,
		"javascript:alert(1)":                   CodeNotGitHub,
		"https://github.com/other/api":          CodeOtherOrg,
		"https://github.com/acme/secret":        CodeUnknownRepo,
		"https://github.com/acme/api/issues/3":  CodeUnsupported,
		"https://github.com/acme/api/pull/abc":  CodeUnsupported,
		"https://github.com/orgs/acme/projects": CodeUnsupported,
		"https://github.com/":                   CodeUnsupported,
	} {
		_, err := Resolve(in, "acme", lookup)
		var e *Error
		if !errors.As(err, &e) || e.Code != code {
			t.Errorf("%q: got %v, want %s", in, err, code)
			continue
		}
		if code == CodeOtherOrg && !strings.Contains(e.Message, "acme") {
			t.Error("message must name the organization")
		}
		if code == CodeUnknownRepo && !strings.Contains(e.Message, "sync") {
			t.Error("message must suggest sync")
		}
	}
	_, err := Resolve("http://github.com/acme/api/issues/3", "acme", lookup)
	var e *Error
	if errors.As(err, &e); e.RepoPath != "/acme/api" || e.GitHubURL != "https://github.com/acme/api/issues/3" {
		t.Errorf("%+v", e)
	}
}
