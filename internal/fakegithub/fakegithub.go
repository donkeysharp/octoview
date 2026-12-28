// Package fakegithub imitates the parts of the GitHub API that Octoview
// uses, with fixed data for the organization "acme". It is for tests only.
package fakegithub

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Request struct {
	Method, Path, Query, Authorization string
	Status                             int
}

type Fake struct {
	// LogBase is the address job logs redirect to.
	LogBase string

	mu        sync.Mutex
	repos     []map[string]any
	overrides map[string]http.HandlerFunc
	requests  []Request
	git       *gitRepo
	pulls     []map[string]any
	runs      []map[string]any
	mux       *http.ServeMux
}

const (
	OpenPull   = 40
	FailedRun  = 1029
	RunningRun = 1030
	FailedJob  = 10292
	RunningJob = 10302
	MatrixRun  = 1028
	ReleaseRun = 1027
	LogLines   = 12_000
)

func New() *Fake {
	f := &Fake{overrides: map[string]http.HandlerFunc{}, git: buildRepo()}
	f.repos = []map[string]any{
		Repo(1, "api", "private", "2026-12-20T10:00:00Z"),
		Repo(2, "web", "public", "2026-12-22T10:00:00Z"),
		Repo(3, "legacy", "private", "2020-01-01T10:00:00Z"),
		Repo(4, "empty", "internal", ""),
	}
	f.repos[1]["language"], f.repos[1]["description"] = "TypeScript", "The website"
	f.repos[2]["archived"] = true
	f.buildPulls()
	f.buildRuns()
	f.routes()
	return f
}

// Repo builds a repository as GitHub returns it.
func Repo(id int, name, visibility, pushed string) map[string]any {
	r := map[string]any{
		"id": id, "name": name, "description": "The " + name + " service", "visibility": visibility,
		"private": visibility != "public", "default_branch": "main", "language": "Go", "archived": false,
		"html_url": "https://github.com/acme/" + name, "pushed_at": nil,
	}
	if pushed != "" {
		r["pushed_at"] = pushed
	}
	return r
}

func (f *Fake) SetRepos(repos ...map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.repos = repos
}

// Override replaces the response for one path. A nil handler restores it.
func (f *Fake) Override(path string, h http.HandlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if h == nil {
		delete(f.overrides, path)
		return
	}
	f.overrides[path] = h
}

func (f *Fake) Requests() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.requests)
}

func (f *Fake) Reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = nil
}

type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (f *Fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rec := &recorder{w, http.StatusOK}
	f.mu.Lock()
	override := f.overrides[r.URL.Path]
	f.mu.Unlock()
	switch {
	case override != nil:
		override(rec, r)
	case !strings.HasPrefix(r.URL.Path, "/logs/") && r.Header.Get("Authorization") == "":
		Fail(rec, http.StatusUnauthorized, "Bad credentials")
	default:
		f.mux.ServeHTTP(rec, r)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, Request{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), rec.status})
}

// Fail writes an error the way GitHub does.
func Fail(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"message": message})
}

func reply(w http.ResponseWriter, r *http.Request, v any) {
	body, _ := json.Marshal(v)
	send(w, r, "application/json", body)
}

func send(w http.ResponseWriter, r *http.Request, contentType string, body []byte) {
	etag := `"` + sha(string(body)) + `"`
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Write(body)
}

// Paginate returns the requested page and sets the Link header.
func Paginate[T any](w http.ResponseWriter, r *http.Request, items []T) []T {
	q := r.URL.Query()
	per, _ := strconv.Atoi(q.Get("per_page"))
	if per == 0 {
		per = 30
	}
	page := max(1, atoi(q.Get("page")))
	last := (len(items) + per - 1) / per
	link := func(p int, rel string) string {
		q.Set("page", strconv.Itoa(p))
		return fmt.Sprintf(`<http://%s%s?%s>; rel="%s"`, r.Host, r.URL.Path, q.Encode(), rel)
	}
	if page < last {
		w.Header().Set("Link", link(page+1, "next")+", "+link(last, "last"))
	}
	start := min((page-1)*per, len(items))
	return append([]T{}, items[start:min(start+per, len(items))]...)
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

func (f *Fake) routes() {
	f.mux = http.NewServeMux()
	get := func(pattern string, h http.HandlerFunc) { f.mux.HandleFunc("GET "+pattern, h) }
	f.mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { Fail(w, 404, "Not Found") })

	get("/orgs/acme/repos", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		repos := slices.Clone(f.repos)
		f.mu.Unlock()
		reply(w, r, Paginate(w, r, repos))
	})
	get("/repos/acme/{repo}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, repo := range f.repos {
			if repo["name"] == r.PathValue("repo") {
				reply(w, r, repo)
				return
			}
		}
		Fail(w, 404, "Not Found")
	})
	f.mux.HandleFunc("GET /repos/acme/empty/git/", func(w http.ResponseWriter, _ *http.Request) {
		Fail(w, 409, "Git Repository is empty.")
	})
	f.gitRoutes(get)
	f.pullRoutes(get)
	f.runRoutes(get)
}

func (f *Fake) gitRoutes(get func(string, http.HandlerFunc)) {
	const base = "/repos/acme/api"
	get(base+"/git/matching-refs/{ref...}", func(w http.ResponseWriter, r *http.Request) {
		out := []map[string]any{}
		for name, target := range f.git.refs {
			if strings.HasPrefix(name, r.PathValue("ref")) {
				out = append(out, map[string]any{"ref": "refs/" + name, "object": map[string]any{"type": target[0], "sha": target[1]}})
			}
		}
		slices.SortFunc(out, func(a, b map[string]any) int { return strings.Compare(a["ref"].(string), b["ref"].(string)) })
		reply(w, r, out)
	})
	lookup := func(kind string, write func(http.ResponseWriter, *http.Request, string, *object)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			id := r.PathValue("sha")
			if o := f.git.objects[id]; o != nil && o.kind == kind {
				write(w, r, id, o)
				return
			}
			Fail(w, 404, "Not Found")
		}
	}
	get(base+"/git/trees/{sha}", lookup("tree", func(w http.ResponseWriter, r *http.Request, id string, o *object) {
		reply(w, r, map[string]any{"sha": id, "tree": o.tree, "truncated": false})
	}))
	get(base+"/git/blobs/{sha}", lookup("blob", func(w http.ResponseWriter, r *http.Request, _ string, o *object) {
		send(w, r, "application/vnd.github.raw", o.data)
	}))
	commit := func(w http.ResponseWriter, r *http.Request, _ string, o *object) { reply(w, r, o.commit) }
	get(base+"/git/commits/{sha}", lookup("commit", commit))
	get(base+"/git/tags/{sha}", lookup("tag", commit))
	get(base+"/commits/{sha}", func(w http.ResponseWriter, r *http.Request) {
		for id, o := range f.git.objects {
			if o.kind == "commit" && strings.HasPrefix(id, r.PathValue("sha")) {
				send(w, r, "application/vnd.github.sha", []byte(id))
				return
			}
		}
		Fail(w, 422, "No commit found for SHA")
	})
	named := func(prefix string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			out := []map[string]any{}
			for name, target := range f.git.refs {
				if n, ok := strings.CutPrefix(name, prefix); ok {
					out = append(out, map[string]any{"name": n, "commit": map[string]any{"sha": target[1]}})
				}
			}
			slices.SortFunc(out, func(a, b map[string]any) int { return strings.Compare(a["name"].(string), b["name"].(string)) })
			reply(w, r, Paginate(w, r, out))
		}
	}
	get(base+"/branches", named("heads/"))
	get(base+"/tags", named("tags/"))
}

func userJSON(login string) map[string]any { return map[string]any{"login": login, "avatar_url": ""} }

func (f *Fake) buildPulls() {
	start := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	for n := OpenPull; n >= 1; n-- {
		p := map[string]any{
			"number": n, "title": fmt.Sprintf("Change number %d", n), "state": "closed", "draft": false,
			"user": userJSON("ada"), "body": "", "created_at": start.AddDate(0, 0, n), "merged_at": start.AddDate(0, 0, n+1),
			"base": map[string]any{"ref": "main"}, "head": map[string]any{"ref": fmt.Sprintf("change-%d", n), "sha": sha("head", strconv.Itoa(n))},
			"labels": []any{}, "commits": 1, "changed_files": 1, "additions": 1, "deletions": 0, "comments": 0,
			"html_url": fmt.Sprintf("https://github.com/acme/api/pull/%d", n),
		}
		switch n {
		case OpenPull:
			p["title"], p["state"], p["merged_at"] = "Add login", "open", nil
			p["body"] = "Adds a **login** page.\n\n<script>window.pwned = true</script>\n\n- [x] tests"
			p["head"] = map[string]any{"ref": "feature/login", "sha": f.git.refs["heads/feature/login"][1]}
			p["labels"] = []any{map[string]any{"name": "enhancement", "color": "a2eeef"}}
			p["commits"], p["changed_files"], p["additions"], p["deletions"], p["comments"] = 3, 5, 6, 3, 2
		case OpenPull - 1:
			p["title"], p["state"], p["merged_at"], p["draft"] = "Draft idea", "open", nil, true
		case OpenPull - 2:
			p["title"], p["merged_at"] = "Rejected idea", nil
		}
		f.pulls = append(f.pulls, p)
	}
}

func pullState(p map[string]any) string {
	switch {
	case p["state"] == "open":
		return "OPEN"
	case p["merged_at"] == nil:
		return "CLOSED"
	}
	return "MERGED"
}

func (f *Fake) graphQL(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Query     string
		Variables struct {
			Name          string
			States        []string
			First, Last   int
			After, Before string
		}
	}
	body, _ := io.ReadAll(r.Body)
	if json.Unmarshal(body, &in) != nil || !strings.HasPrefix(in.Query, "query(") {
		Fail(w, 400, "Problems parsing JSON")
		return
	}
	if in.Variables.Name != "api" {
		in.Variables.States = nil
	}
	counts := map[string]int{}
	var match []map[string]any
	for _, p := range f.pulls {
		if in.Variables.Name == "api" {
			counts[pullState(p)]++
		}
		if slices.Contains(in.Variables.States, pullState(p)) {
			match = append(match, p)
		}
	}
	from, to := 0, len(match)
	if in.Variables.After != "" {
		from = atoi(in.Variables.After) + 1
	}
	if in.Variables.Before != "" {
		to = atoi(in.Variables.Before)
	}
	if in.Variables.First > 0 {
		to = min(to, from+in.Variables.First)
	} else {
		from = max(from, to-in.Variables.Last)
	}
	nodes := []any{}
	for _, p := range match[from:to] {
		nodes = append(nodes, map[string]any{
			"number": p["number"], "title": p["title"], "state": pullState(p), "isDraft": p["draft"], "createdAt": p["created_at"],
			"author": map[string]any{"login": "ada", "avatarUrl": ""}, "labels": map[string]any{"nodes": p["labels"]},
			"comments": map[string]any{"totalCount": p["comments"]},
		})
	}
	total := func(s string) any { return map[string]any{"totalCount": counts[s]} }
	reply(w, r, map[string]any{"data": map[string]any{"repository": map[string]any{
		"open": total("OPEN"), "closed": total("CLOSED"), "merged": total("MERGED"),
		"page": map[string]any{"nodes": nodes, "pageInfo": map[string]any{
			"hasNextPage": to < len(match), "hasPreviousPage": from > 0,
			"startCursor": strconv.Itoa(from), "endCursor": strconv.Itoa(to - 1),
		}},
	}}})
}

func (f *Fake) pullRoutes(get func(string, http.HandlerFunc)) {
	f.mux.HandleFunc("POST /graphql", f.graphQL)
	const base = "/repos/acme/api/pulls/{n}"
	get(base, func(w http.ResponseWriter, r *http.Request) {
		n := atoi(r.PathValue("n"))
		if n < 1 || n > OpenPull {
			Fail(w, 404, "Not Found")
			return
		}
		reply(w, r, f.pulls[OpenPull-n])
	})
	// The detail lists exist for the main pull request and are empty for others.
	list := func(pattern string, items []map[string]any) {
		get(pattern, func(w http.ResponseWriter, r *http.Request) {
			if r.PathValue("n") != strconv.Itoa(OpenPull) {
				reply(w, r, []any{})
				return
			}
			reply(w, r, Paginate(w, r, items))
		})
	}
	hunk := "@@ -1,2 +1,3 @@\n package src\n \n+func Login() {}"
	list("/repos/acme/api/issues/{n}/comments", []map[string]any{
		{"id": 1, "user": userJSON("grace"), "body": "Looks *good* overall.", "created_at": "2026-12-11T09:00:00Z"},
		{"id": 2, "user": nil, "body": "Merging soon.", "created_at": "2026-12-11T12:00:00Z"},
	})
	list(base+"/reviews", []map[string]any{
		{"id": 11, "user": userJSON("grace"), "body": "Please fix the name.", "state": "CHANGES_REQUESTED", "submitted_at": "2026-12-11T10:00:00Z"},
		{"id": 12, "user": userJSON("ada"), "body": "", "state": "COMMENTED", "submitted_at": "2026-12-11T10:30:00Z"},
		{"id": 13, "user": userJSON("grace"), "body": "", "state": "APPROVED", "submitted_at": "2026-12-11T11:00:00Z"},
		{"id": 14, "user": userJSON("owner"), "body": "private draft", "state": "PENDING"},
	})
	list(base+"/comments", []map[string]any{
		{"id": 22, "in_reply_to_id": 21, "pull_request_review_id": 12, "path": "src/login.go", "line": 3, "diff_hunk": hunk, "user": userJSON("ada"), "body": "Done.", "created_at": "2026-12-11T10:30:00Z"},
		{"id": 21, "pull_request_review_id": 11, "path": "src/login.go", "line": 3, "diff_hunk": hunk, "user": userJSON("grace"), "body": "Rename this.", "created_at": "2026-12-11T10:00:00Z"},
	})
	commit := func(n int, message string) map[string]any {
		return map[string]any{"sha": sha("pc", message), "author": userJSON("ada"), "commit": map[string]any{
			"message": message, "author": map[string]any{"name": "Ada", "date": fmt.Sprintf("2026-12-10T0%d:00:00Z", n)}}}
	}
	list(base+"/commits", []map[string]any{commit(1, "Start login"), commit(2, "Add form"), commit(3, "Add login\n\nDetails.")})
	list(base+"/files", []map[string]any{
		{"filename": "src/login.go", "status": "added", "additions": 3, "deletions": 0, "patch": "@@ -0,0 +1,3 @@\n+package src\n+\n+func Login() {}"},
		{"filename": "src/app.go", "status": "modified", "additions": 1, "deletions": 1, "patch": "@@ -1,3 +1,3 @@ package src\n package src\n \n-const Name = \"api\"\n+const Name = \"login\""},
		{"filename": "main.go", "status": "removed", "additions": 0, "deletions": 1, "patch": "@@ -1 +0,0 @@\n-package main"},
		{"filename": "docs/new.md", "previous_filename": "docs/old.md", "status": "renamed", "additions": 2, "deletions": 1, "patch": "@@ -1 +1,2 @@\n-old\n+new\n+text\n\\ No newline at end of file"},
		{"filename": "docs/logo.png", "status": "modified", "additions": 0, "deletions": 0},
	})
	get("/repos/acme/api/commits/{sha}/status", func(w http.ResponseWriter, r *http.Request) {
		statuses := []map[string]any{}
		if r.PathValue("sha") == f.git.refs["heads/feature/login"][1] {
			statuses = append(statuses, map[string]any{"context": "ci/external", "state": "success", "description": "All good", "target_url": "https://ci.example.com/1"})
		}
		reply(w, r, map[string]any{"state": "success", "statuses": Paginate(w, r, statuses)})
	})
}

func (f *Fake) buildRuns() {
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	for id := RunningRun; id > RunningRun-30; id-- {
		begin := start.Add(time.Duration(id-1000) * time.Hour)
		run := map[string]any{
			"id": id, "display_title": fmt.Sprintf("Commit for run %d", id), "name": "CI", "workflow_id": 7, "path": ".github/workflows/ci.yml",
			"run_number": id - 1000, "run_attempt": 1, "status": "completed", "conclusion": "success",
			"head_branch": "main", "head_sha": f.git.refs["heads/main"][1], "event": "push", "actor": userJSON("ada"),
			"run_started_at": begin, "created_at": begin, "updated_at": begin.Add(95 * time.Second),
			"html_url": fmt.Sprintf("https://github.com/acme/api/actions/runs/%d", id),
		}
		switch id {
		case RunningRun:
			run["status"], run["conclusion"] = "in_progress", nil
			run["run_started_at"] = time.Now().Add(-time.Minute).UTC()
		case FailedRun:
			run["conclusion"], run["head_branch"], run["event"] = "failure", "feature/login", "pull_request"
			run["head_sha"] = f.git.refs["heads/feature/login"][1]
		case MatrixRun:
			run["name"], run["workflow_id"], run["conclusion"] = "Nightly", 8, "cancelled"
			run["path"] = ".github/workflows/nightly.yml@refs/heads/main"
		case ReleaseRun:
			run["name"], run["workflow_id"], run["path"] = "Release", 9, ".github/workflows/release.yml"
		}
		f.runs = append(f.runs, run)
	}
}

var workflows = map[string]string{
	"ci.yml": `on: push
jobs:
  build: {runs-on: ubuntu-latest}
  test: {needs: build}
  deploy: {needs: [test]}
`,
	"nightly.yml": `on: schedule
jobs:
  matrix:
    strategy: {matrix: "${{ fromJSON(vars.LIST) }}"}
  report: {needs: matrix}
`,
	"release.yml": `on: push
jobs:
  build: {name: "Build ${{ github.ref_name }}"}
  lint: {}
  test:
    needs: build
    strategy: {matrix: {os: [linux, mac], node: [20, 22]}}
  e2e: {needs: build}
  docs: {needs: build}
  deploy:
    needs: [build, lint, test, e2e]
    uses: ./.github/workflows/deploy.yml
  notify: {needs: [deploy, docs]}
`,
}

func step(n int, name, status string, conclusion any) map[string]any {
	return map[string]any{"number": n, "name": name, "status": status, "conclusion": conclusion,
		"started_at": "2026-12-02T14:00:00Z", "completed_at": "2026-12-02T14:00:05Z"}
}

func jobs(run int) []map[string]any {
	job := func(k int, name, status string, conclusion any, steps ...map[string]any) map[string]any {
		id := run*10 + k
		return map[string]any{"id": id, "run_id": run, "name": name, "status": status, "conclusion": conclusion,
			"started_at": "2026-12-02T14:00:00Z", "completed_at": "2026-12-02T14:01:10Z", "steps": steps,
			"html_url": fmt.Sprintf("https://github.com/acme/api/actions/runs/%d/job/%d", run, id)}
	}
	done := step(1, "Checkout", "completed", "success")
	switch run {
	case FailedRun:
		return []map[string]any{
			job(1, "build", "completed", "success", done, step(2, "Compile", "completed", "success")),
			job(2, "test", "completed", "failure", done, step(2, "Run tests", "completed", "failure"), step(3, "Upload report", "completed", "skipped")),
			job(3, "deploy", "completed", "skipped"),
		}
	case RunningRun:
		return []map[string]any{
			job(1, "build", "completed", "success", done),
			job(2, "test", "in_progress", nil, done, step(2, "Run tests", "in_progress", nil), step(3, "Upload report", "queued", nil)),
		}
	case MatrixRun:
		var out []map[string]any
		for i := range 130 {
			j := job(0, fmt.Sprintf("matrix (%d)", i), "completed", "cancelled")
			j["id"] = 900_000 + i
			out = append(out, j)
		}
		return out
	case ReleaseRun:
		var out []map[string]any
		for i, name := range []string{
			"Build main", "lint", "test (linux, 20)", "test (linux, 22)", "test (mac, 22)", "e2e", "docs", "deploy / upload", "deploy / verify", "notify",
		} {
			out = append(out, job(i, name, "completed", "success", done))
		}
		return out
	}
	return []map[string]any{job(1, "build", "completed", "success", done)}
}

func (f *Fake) runRoutes(get func(string, http.HandlerFunc)) {
	const base = "/repos/acme/api/actions"
	get("/repos/acme/api/contents/.github/workflows/{file}", func(w http.ResponseWriter, r *http.Request) {
		text, ok := workflows[r.PathValue("file")]
		if !ok {
			Fail(w, 404, "Not Found")
			return
		}
		reply(w, r, map[string]any{"type": "file", "encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(text))})
	})
	get(base+"/workflows", func(w http.ResponseWriter, r *http.Request) {
		reply(w, r, map[string]any{"total_count": 2, "workflows": []map[string]any{
			{"id": 7, "name": "CI", "path": ".github/workflows/ci.yml"},
			{"id": 8, "name": "Nightly", "path": ".github/workflows/nightly.yml"},
		}})
	})
	get("/repos/acme/{repo}/actions/workflows", func(w http.ResponseWriter, r *http.Request) {
		reply(w, r, map[string]any{"total_count": 0, "workflows": []any{}})
	})
	get("/repos/acme/{repo}/actions/runs", func(w http.ResponseWriter, r *http.Request) {
		reply(w, r, map[string]any{"total_count": 0, "workflow_runs": []any{}})
	})
	list := func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		workflow := map[string]int{"ci.yml": 7, "7": 7, "nightly.yml": 8, "8": 8}[r.PathValue("workflow")]
		if r.PathValue("workflow") != "" && workflow == 0 {
			Fail(w, 404, "Not Found")
			return
		}
		out := []map[string]any{}
		for _, run := range f.runs {
			s := q.Get("status")
			if (workflow == 0 || run["workflow_id"] == workflow) &&
				(q.Get("branch") == "" || run["head_branch"] == q.Get("branch")) &&
				(q.Get("head_sha") == "" || run["head_sha"] == q.Get("head_sha")) &&
				(s == "" || run["status"] == s || run["conclusion"] == s) {
				out = append(out, run)
			}
		}
		reply(w, r, map[string]any{"total_count": len(out), "workflow_runs": Paginate(w, r, out)})
	}
	get(base+"/runs", list)
	get(base+"/workflows/{workflow}/runs", list)
	get(base+"/runs/{id}", func(w http.ResponseWriter, r *http.Request) {
		for _, run := range f.runs {
			if strconv.Itoa(run["id"].(int)) == r.PathValue("id") {
				reply(w, r, run)
				return
			}
		}
		Fail(w, 404, "Not Found")
	})
	get(base+"/runs/{id}/jobs", func(w http.ResponseWriter, r *http.Request) {
		all := jobs(atoi(r.PathValue("id")))
		reply(w, r, map[string]any{"total_count": len(all), "jobs": Paginate(w, r, all)})
	})
	get(base+"/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := atoi(r.PathValue("id"))
		for _, job := range jobs(id / 10) {
			if job["id"] == id {
				reply(w, r, job)
				return
			}
		}
		Fail(w, 404, "Not Found")
	})
	get(base+"/jobs/{id}/logs", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, f.LogBase+"/logs/"+r.PathValue("id")+"?sig=signed", http.StatusFound)
	})
	get("/logs/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		stamp := "2026-12-02T14:00:01.1234567Z "
		if r.PathValue("id") != strconv.Itoa(FailedJob) {
			io.WriteString(w, "\uFEFF"+stamp+"##[group]Checkout\n"+stamp+"\x1b[32mok\x1b[0m\n")
			return
		}
		for i := 1; i < LogLines; i++ {
			fmt.Fprintf(w, "%sline %d\n", stamp, i)
		}
		fmt.Fprintf(w, "%s##[error]\x1b[31mTestLogin failed\x1b[0m\n", stamp)
	})
}
