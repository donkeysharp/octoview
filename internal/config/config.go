// Package config reads settings from environment variables and an optional
// .env file.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strings"

	"github.com/joho/godotenv"
)

const (
	EnvToken  = "OCTOVIEW_GITHUB_TOKEN"
	EnvOrg    = "OCTOVIEW_ORG"
	EnvAddr   = "OCTOVIEW_ADDR"
	EnvDB     = "OCTOVIEW_DB"
	EnvAPIURL = "OCTOVIEW_GITHUB_API_URL"
)

// Vars lists every supported variable.
var Vars = []string{EnvToken, EnvOrg, EnvAddr, EnvDB, EnvAPIURL}

type Config struct {
	Token  string
	Org    string
	Addr   string
	DB     string
	APIURL string
}

var orgPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// Load reads settings. Variables set in the environment win over envFile,
// which may be missing.
func Load(envFile string) (Config, error) {
	file, err := godotenv.Read(envFile)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		// The library's message can quote the file, which holds the token.
		return Config{}, fmt.Errorf("cannot read or parse %s", envFile)
	}
	get := func(name, fallback string) string {
		value, ok := os.LookupEnv(name)
		if !ok {
			value = file[name]
		}
		if value = strings.TrimSpace(value); value == "" {
			return fallback
		}
		return value
	}
	c := Config{
		Token:  get(EnvToken, ""),
		Org:    get(EnvOrg, ""),
		Addr:   get(EnvAddr, "127.0.0.1:8080"),
		DB:     get(EnvDB, "./octoview.db"),
		APIURL: get(EnvAPIURL, "https://api.github.com"),
	}
	var missing []string
	if c.Token == "" {
		missing = append(missing, EnvToken)
	}
	if c.Org == "" {
		missing = append(missing, EnvOrg)
	}
	if len(missing) > 0 {
		return Config{}, fmt.Errorf("missing required setting: %s", strings.Join(missing, ", "))
	}
	if !orgPattern.MatchString(c.Org) {
		return Config{}, fmt.Errorf("%s must be an organization login such as acme, not a URL", EnvOrg)
	}
	return c, nil
}
