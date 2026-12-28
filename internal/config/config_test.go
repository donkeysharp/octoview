package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func clearEnv(t *testing.T) {
	t.Helper()
	for _, name := range Vars {
		t.Setenv(name, "") // registers the restore
		os.Unsetenv(name)
	}
}

func writeEnv(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDefaultsWithoutFile(t *testing.T) {
	clearEnv(t)
	t.Setenv(EnvToken, "tok")
	t.Setenv(EnvOrg, "acme")
	c, err := Load(filepath.Join(t.TempDir(), ".env"))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{Token: "tok", Org: "acme", Addr: "127.0.0.1:8080", DB: "./octoview.db", APIURL: "https://api.github.com"}
	if c != want {
		t.Fatalf("got %+v, want %+v", c, want)
	}
}

func TestMissingSettingsAreNamed(t *testing.T) {
	clearEnv(t)
	_, err := Load("does-not-exist")
	if err == nil || !strings.Contains(err.Error(), EnvToken) || !strings.Contains(err.Error(), EnvOrg) {
		t.Fatalf("error should name both settings, got %v", err)
	}
	t.Setenv(EnvToken, "tok")
	_, err = Load("does-not-exist")
	if err == nil || strings.Contains(err.Error(), EnvToken) || !strings.Contains(err.Error(), EnvOrg) {
		t.Fatalf("error should name only the organization, got %v", err)
	}
}

func TestEnvironmentWinsOverFile(t *testing.T) {
	clearEnv(t)
	path := writeEnv(t, EnvToken+"=file-token\n"+EnvOrg+"=file-org\n")
	t.Setenv(EnvOrg, "env-org")
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Token != "file-token" || c.Org != "env-org" {
		t.Fatalf("got %+v", c)
	}
}

func TestMalformedFileDoesNotLeak(t *testing.T) {
	clearEnv(t)
	path := writeEnv(t, "github_pat_secret value without equals\n")
	_, err := Load(path)
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), path) || strings.Contains(err.Error(), "secret") {
		t.Fatalf("error must name the file and not its content: %v", err)
	}
}

func TestOrgURLRejected(t *testing.T) {
	clearEnv(t)
	t.Setenv(EnvToken, "tok")
	t.Setenv(EnvOrg, "https://github.com/acme")
	if _, err := Load("does-not-exist"); err == nil {
		t.Fatal("expected an error")
	}
}

func TestVariablesAreDocumented(t *testing.T) {
	for _, file := range []string{"../../README.md", "../../.env.example"} {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range Vars {
			if !strings.Contains(string(content), name) {
				t.Errorf("%s does not mention %s", file, name)
			}
		}
	}
}
