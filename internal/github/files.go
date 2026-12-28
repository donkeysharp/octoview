package github

import (
	"bytes"
	"context"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	gh "github.com/google/go-github/v88/github"

	"octoview/internal/cache"
)

const (
	// MaxText is the largest file whose content is shown.
	MaxText = 1 << 20
	// MaxRaw is the largest image served, such as one used in a README.
	MaxRaw = 10 << 20
)

// ImageTypes maps the extensions served as images to their media type.
var ImageTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".gif": "image/gif", ".webp": "image/webp", ".svg": "image/svg+xml",
}

type Refs struct {
	Branches []string `json:"branches"`
	Tags     []string `json:"tags"`
}

func (c *Client) Refs(ctx context.Context, repo string) (Refs, error) {
	ctx = withTTL(ctx, ttlRefs)
	refs := Refs{Branches: []string{}, Tags: []string{}}
	branches, err := all(ctx, func(ctx context.Context, o gh.ListOptions) ([]*gh.Branch, *gh.Response, error) {
		return c.gh.Repositories.ListBranches(ctx, c.org, repo, &gh.BranchListOptions{ListOptions: o})
	})
	if err != nil {
		return refs, err
	}
	tags, err := all(ctx, func(ctx context.Context, o gh.ListOptions) ([]*gh.RepositoryTag, *gh.Response, error) {
		return c.gh.Repositories.ListTags(ctx, c.org, repo, &o)
	})
	if err != nil {
		return refs, err
	}
	for _, b := range branches {
		refs.Branches = append(refs.Branches, b.GetName())
	}
	for _, t := range tags {
		refs.Tags = append(refs.Tags, t.GetName())
	}
	return refs, nil
}

// Location is a ref and path split from a joined string.
type Location struct {
	Ref     string `json:"ref"`
	RefType string `json:"refType"` // branch, tag, or commit
	Path    string `json:"path"`
	// CommitSHA is the commit the ref points to.
	CommitSHA string `json:"commitSha"`
}

var (
	shaPattern  = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
	fullPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// Resolve splits "ref/path", where the ref may contain slashes. An empty
// refPath, or a leading HEAD, means the default branch.
func (c *Client) Resolve(ctx context.Context, repo, defaultBranch, refPath string) (Location, error) {
	refPath = strings.Trim(refPath, "/")
	first, rest, _ := strings.Cut(refPath, "/")
	if first == "" || first == "HEAD" {
		return c.resolveDefault(ctx, repo, defaultBranch, rest)
	}
	if !fullPattern.MatchString(first) { // GitHub does not allow refs named like a full SHA
		for _, kind := range []struct{ prefix, name string }{{"heads/", "branch"}, {"tags/", "tag"}} {
			loc, found, err := c.matchRef(ctx, repo, kind.prefix, kind.name, refPath)
			if err != nil || found {
				return loc, err
			}
		}
	}
	if !shaPattern.MatchString(first) {
		return Location{}, notFound()
	}
	sha, _, err := c.gh.Repositories.GetCommitSHA1(withTTL(ctx, ttlRefs), c.org, repo, first, "")
	if err != nil {
		return Location{}, mapError(err)
	}
	return Location{Ref: first, RefType: "commit", Path: rest, CommitSHA: strings.TrimSpace(sha)}, nil
}

func (c *Client) resolveDefault(ctx context.Context, repo, branch, rest string) (Location, error) {
	if branch != "" {
		loc, found, err := c.matchRef(ctx, repo, "heads/", "branch", branch+"/"+rest)
		if err != nil || found {
			return loc, err
		}
	}
	// The catalog may predate a change of the default branch.
	r, _, err := c.gh.Repositories.Get(withTTL(ctx, ttlRefs), c.org, repo)
	if err != nil {
		return Location{}, mapError(err)
	}
	loc, found, err := c.matchRef(ctx, repo, "heads/", "branch", r.GetDefaultBranch()+"/"+rest)
	if err != nil || found {
		return loc, err
	}
	return Location{}, statusError(409, nil)
}

// matchRef finds the longest ref that is a prefix of refPath on a "/" boundary.
func (c *Client) matchRef(ctx context.Context, repo, prefix, kind, refPath string) (Location, bool, error) {
	refPath = strings.Trim(refPath, "/")
	first, _, _ := strings.Cut(refPath, "/")
	refs, _, err := c.gh.Git.ListMatchingRefs(withTTL(ctx, ttlRefs), c.org, repo, prefix+first)
	if err != nil {
		if err = mapError(err); hasCode(err, CodeNotFound) {
			return Location{}, false, nil
		}
		return Location{}, false, err
	}
	var best *gh.Reference
	name := ""
	for _, ref := range refs {
		n := strings.TrimPrefix(ref.GetRef(), "refs/"+prefix)
		if (refPath == n || strings.HasPrefix(refPath, n+"/")) && len(n) > len(name) {
			best, name = ref, n
		}
	}
	if best == nil {
		return Location{}, false, nil
	}
	sha := best.GetObject().GetSHA()
	for typ := best.GetObject().GetType(); typ == "tag"; { // annotated tag
		tag, _, err := c.gh.Git.GetTag(withTTL(ctx, cache.Forever), c.org, repo, sha)
		if err != nil {
			return Location{}, false, mapError(err)
		}
		sha, typ = tag.GetObject().GetSHA(), tag.GetObject().GetType()
	}
	return Location{
		Ref: name, RefType: kind, CommitSHA: sha,
		Path: strings.TrimPrefix(strings.TrimPrefix(refPath, name), "/"),
	}, true, nil
}

type Commit struct {
	SHA     string     `json:"sha"`
	Message string     `json:"message"`
	Author  User       `json:"author"`
	Date    *time.Time `json:"date"`
}

type Entry struct {
	Name string `json:"name"`
	Type string `json:"type"` // dir, file, symlink, or submodule
	SHA  string `json:"sha"`
	Size int    `json:"size"`
}

type Directory struct {
	Location
	Commit  Commit  `json:"commit"`
	Entries []Entry `json:"entries"`
}

func (c *Client) tree(ctx context.Context, repo, sha string) ([]Entry, error) {
	t, _, err := c.gh.Git.GetTree(withTTL(ctx, cache.Forever), c.org, repo, sha, false)
	if err != nil {
		return nil, mapError(err)
	}
	entries := make([]Entry, 0, len(t.Entries))
	for _, e := range t.Entries {
		kind := "file"
		switch e.GetMode() {
		case "040000":
			kind = "dir"
		case "120000":
			kind = "symlink"
		case "160000":
			kind = "submodule"
		}
		entries = append(entries, Entry{Name: e.GetPath(), Type: kind, SHA: e.GetSHA(), Size: e.GetSize()})
	}
	return entries, nil
}

// find walks from the commit's root tree to the entry at loc.Path.
func (c *Client) find(ctx context.Context, repo string, loc Location) (Entry, *gh.Commit, error) {
	entry, commit, err := c.walk(ctx, repo, loc)
	if hasCode(err, CodeNotFound) {
		missing := notFound()
		missing.Message = "This path does not exist at " + loc.Ref + "."
		missing.Ref = loc.Ref
		err = missing
	}
	return entry, commit, err
}

func (c *Client) walk(ctx context.Context, repo string, loc Location) (Entry, *gh.Commit, error) {
	commit, _, err := c.gh.Git.GetCommit(withTTL(ctx, cache.Forever), c.org, repo, loc.CommitSHA)
	if err != nil {
		return Entry{}, nil, mapError(err)
	}
	at := Entry{Type: "dir", SHA: commit.GetTree().GetSHA()}
	if loc.Path == "" {
		return at, commit, nil
	}
	for name := range strings.SplitSeq(loc.Path, "/") {
		if at.Type != "dir" {
			return Entry{}, nil, notFound()
		}
		entries, err := c.tree(ctx, repo, at.SHA)
		if err != nil {
			return Entry{}, nil, err
		}
		i := slices.IndexFunc(entries, func(e Entry) bool { return e.Name == name })
		if i < 0 {
			return Entry{}, nil, notFound()
		}
		at = entries[i]
	}
	return at, commit, nil
}

func (c *Client) Directory(ctx context.Context, repo, defaultBranch, refPath string) (Directory, error) {
	loc, err := c.Resolve(ctx, repo, defaultBranch, refPath)
	if err != nil {
		return Directory{}, err
	}
	at, commit, err := c.find(ctx, repo, loc)
	if err != nil {
		return Directory{}, err
	}
	switch at.Type {
	case "dir":
	case "submodule":
		return Directory{}, notFound()
	default:
		return Directory{}, newError(CodeIsFile, "This path is a file.")
	}
	entries, err := c.tree(ctx, repo, at.SHA)
	if err != nil {
		return Directory{}, err
	}
	slices.SortStableFunc(entries, func(a, b Entry) int {
		if (a.Type == "dir") != (b.Type == "dir") {
			if a.Type == "dir" {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	author := commit.GetAuthor()
	return Directory{
		Location: loc,
		Commit: Commit{
			SHA: loc.CommitSHA, Message: commit.GetMessage(),
			Author: User{Login: author.GetName()}, Date: authorDate(author),
		},
		Entries: entries,
	}, nil
}

type File struct {
	Location
	SHA  string `json:"sha"`
	Size int    `json:"size"`
	Kind string `json:"kind"` // text, image, binary, or too_large
	Text string `json:"text"`
}

func (c *Client) File(ctx context.Context, repo, defaultBranch, refPath string) (File, error) {
	loc, err := c.Resolve(ctx, repo, defaultBranch, refPath)
	if err != nil {
		return File{}, err
	}
	at, _, err := c.find(ctx, repo, loc)
	if err != nil {
		return File{}, err
	}
	if at.Type == "dir" {
		return File{}, newError(CodeIsDirectory, "This path is a directory.")
	}
	if at.Type == "submodule" {
		return File{}, notFound()
	}
	f := File{Location: loc, SHA: at.SHA, Size: at.Size}
	if at.Size > MaxText {
		f.Kind = "too_large"
		return f, nil
	}
	image := ImageTypes[strings.ToLower(path.Ext(loc.Path))]
	if image != "" && image != "image/svg+xml" && at.Type == "file" {
		f.Kind = "image"
		return f, nil
	}
	data, err := c.blob(ctx, repo, at.SHA)
	if err != nil {
		return File{}, err
	}
	switch {
	case bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0:
		f.Kind = "binary"
	case image != "" && at.Type == "file":
		f.Kind, f.Text = "image", validText(data) // SVG also has a source view
	default:
		f.Kind, f.Text = "text", validText(data)
	}
	return f, nil
}

func validText(data []byte) string {
	if utf8.Valid(data) {
		return string(data)
	}
	return strings.ToValidUTF8(string(data), "\uFFFD")
}

func (c *Client) blob(ctx context.Context, repo, sha string) ([]byte, error) {
	data, _, err := c.gh.Git.GetBlobRaw(withTTL(ctx, cache.Forever), c.org, repo, sha)
	return data, mapError(err)
}

// Image returns the bytes and media type of an image file.
func (c *Client) Image(ctx context.Context, repo, defaultBranch, refPath string) ([]byte, string, error) {
	media := ImageTypes[strings.ToLower(path.Ext(refPath))]
	if media == "" {
		return nil, "", newError(CodeUnsupportedMedia, "Only images are served as raw files.")
	}
	loc, err := c.Resolve(ctx, repo, defaultBranch, refPath)
	if err != nil {
		return nil, "", err
	}
	at, _, err := c.find(ctx, repo, loc)
	if err != nil {
		return nil, "", err
	}
	if at.Type != "file" {
		return nil, "", notFound()
	}
	if at.Size > MaxRaw {
		return nil, "", newError(CodeUnsupportedMedia, "This image is too large to show.")
	}
	data, err := c.blob(ctx, repo, at.SHA)
	return data, media, err
}
