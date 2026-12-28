// Package resolve maps GitHub URLs to Octoview paths.
package resolve

import (
	"net/url"
	"regexp"
	"strings"
)

const (
	CodeNotGitHub   = "not_github"
	CodeOtherOrg    = "other_organization"
	CodeUnknownRepo = "unknown_repository"
	CodeUnsupported = "unsupported_page"
)

type Error struct {
	Code    string
	Message string
	// RepoPath and GitHubURL offer alternatives to an unsupported page.
	RepoPath  string
	GitHubURL string
}

func (e *Error) Error() string { return e.Message }

var (
	number  = regexp.MustCompile(`^[1-9][0-9]*$`)
	scheme  = regexp.MustCompile(`^(?i:https?|ssh|git)://`)
	scpLike = regexp.MustCompile(`^(?i)(?:[a-z0-9_-]+@)?github\.com:([^/].*)$`)
	// Lines may carry columns, as in #L10C3-L20C5.
	lines = regexp.MustCompile(`^L([0-9]+)(?:C[0-9]+)?(?:-L?([0-9]+)(?:C[0-9]+)?)?$`)
)

// Lookup returns a repository's stored name, ignoring case.
type Lookup func(name string) (string, bool)

// Resolve returns the Octoview path for a GitHub URL. Errors are *Error.
func Resolve(input, org string, lookup Lookup) (string, error) {
	u := parse(input)
	if u == nil {
		return "", &Error{Code: CodeNotGitHub, Message: "Enter a GitHub URL, such as https://github.com/" + org + "/repository."}
	}
	parts := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
	if len(parts) == 0 {
		return "", &Error{Code: CodeUnsupported, Message: "This GitHub page has no equivalent in Octoview.", GitHubURL: "https://github.com/"}
	}
	if len(parts) > 1 && strings.EqualFold(parts[0], "orgs") {
		if strings.EqualFold(parts[1], org) && (len(parts) == 2 || parts[2] == "repositories") {
			return "/", nil
		}
		parts = parts[1:]
		if strings.EqualFold(parts[0], org) {
			return "", unsupported(u, "")
		}
	}
	if !strings.EqualFold(parts[0], org) {
		return "", &Error{Code: CodeOtherOrg, Message: "This Octoview only shows the " + org + " organization."}
	}
	if len(parts) == 1 {
		return "/", nil
	}
	name, ok := lookup(strings.TrimSuffix(parts[1], ".git"))
	if !ok { // a repository name may itself end in .git only in clone URLs
		return "", &Error{Code: CodeUnknownRepo, Message: "The repository " + parts[1] + " is not in the catalog. If it is new, run \"octoview sync\" on the server."}
	}
	repo := "/" + org + "/" + name
	if path, ok := page(parts[2:], u); ok {
		return repo + path, nil
	}
	return "", unsupported(u, repo)
}

func unsupported(u *url.URL, repo string) *Error {
	original := url.URL{Scheme: "https", Host: "github.com", Path: u.Path, RawQuery: u.RawQuery, Fragment: u.Fragment}
	return &Error{
		Code: CodeUnsupported, Message: "Octoview does not have this kind of page.",
		RepoPath: repo, GitHubURL: original.String(),
	}
}

func parse(input string) *url.URL {
	input = strings.TrimSpace(input)
	if m := scpLike.FindStringSubmatch(input); m != nil {
		input = "https://github.com/" + m[1]
	} else if !scheme.MatchString(input) {
		input = "https://" + input
	}
	u, err := url.Parse(input)
	if err != nil {
		return nil
	}
	if host := strings.ToLower(u.Hostname()); host != "github.com" && host != "www.github.com" {
		return nil
	}
	return u
}

// page maps what follows the repository in the path.
func page(parts []string, u *url.URL) (string, bool) {
	at := func(i int) string {
		if i < len(parts) {
			return parts[i]
		}
		return ""
	}
	switch at(0) {
	case "":
		return "", true
	case "tree", "blob":
		if at(1) == "" {
			return "", false
		}
		out := url.URL{Path: "/" + strings.Join(parts, "/")}
		path := out.EscapedPath()
		if at(0) == "blob" {
			if m := lines.FindStringSubmatch(u.Fragment); m != nil {
				path += "#L" + m[1]
				if m[2] != "" {
					path += "-L" + m[2]
				}
			}
		}
		return path, true
	case "pulls":
		return "/pulls", len(parts) == 1
	case "pull":
		if !number.MatchString(at(1)) {
			return "", false
		}
		base := "/pull/" + at(1)
		switch at(2) {
		case "":
			return base, true
		case "commits", "checks", "files":
			return base + "/" + at(2), true
		case "changes": // GitHub's newer name for the files tab
			return base + "/files", true
		}
		return "", false
	case "actions":
		switch {
		case len(parts) == 1:
			return "/actions", true
		case at(1) == "workflows" && len(parts) == 3:
			return "/actions?workflow=" + url.QueryEscape(at(2)), true
		case at(1) == "runs" && number.MatchString(at(2)):
			base := "/actions/runs/" + at(2)
			if at(3) == "job" && number.MatchString(at(4)) {
				return base + "/job/" + at(4), true
			}
			return base, len(parts) == 3 || at(3) == "attempts"
		}
	}
	return "", false
}
