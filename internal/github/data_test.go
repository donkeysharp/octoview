package github

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"octoview/internal/fakegithub"
)

func TestResolveRefs(t *testing.T) {
	f := setup(t)
	feature := must(f.Resolve(ctx, "api", "main", "feature/login"))(t).CommitSHA
	for _, tc := range []struct{ in, ref, kind, path string }{
		{"", "main", "branch", ""},
		{"HEAD/src", "main", "branch", "src"},
		{"main/docs/guide.md", "main", "branch", "docs/guide.md"},
		{"feature/login/src", "feature/login", "branch", "src"},
		{"v1.0/README.md", "v1.0", "tag", "README.md"},
		{"both/src", "both", "branch", "src"},
		{feature + "/src", feature, "commit", "src"},
		{feature[:8] + "/src", feature[:8], "commit", "src"},
	} {
		got := must(f.Resolve(ctx, "api", "main", tc.in))(t)
		if got.Ref != tc.ref || got.RefType != tc.kind || got.Path != tc.path || len(got.CommitSHA) != 40 {
			t.Errorf("%q: got %+v", tc.in, got)
		}
	}
	for _, in := range []string{"nope/src", "feature/log", "abcdef1"} {
		_, err := f.Resolve(ctx, "api", "main", in)
		wantCode(t, err, CodeNotFound)
	}
	// The default branch was renamed after the last sync.
	if got := must(f.Resolve(ctx, "api", "master", ""))(t); got.Ref != "main" {
		t.Errorf("got %+v", got)
	}
}

func names(entries []Entry) []string {
	out := []string{}
	for _, e := range entries {
		out = append(out, e.Name+":"+e.Type)
	}
	return out
}

func TestDirectory(t *testing.T) {
	f := setup(t)
	root := must(f.Directory(ctx, "api", "main", ""))(t)
	want := []string{"assets:dir", "docs:dir", "many:dir", "src:dir", "vendor:dir", "README.md:file", "link:symlink", "main.go:file"}
	if got := names(root.Entries); !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
	if root.Commit.Message != "Add the docs folder\n\nWith a guide." || root.Commit.Author.Login != "Ada Lovelace" || root.Commit.Date == nil {
		t.Errorf("commit %+v", root.Commit)
	}
	if many := must(f.Directory(ctx, "api", "main", "main/many"))(t); len(many.Entries) != 1200 {
		t.Errorf("%d entries", len(many.Entries))
	}
	if v := must(f.Directory(ctx, "api", "main", "main/vendor"))(t); v.Entries[0].Type != "submodule" {
		t.Errorf("%+v", v.Entries)
	}
	_, err := f.Directory(ctx, "api", "main", "feature/login/missing/dir")
	if e := wantCode(t, err, CodeNotFound); e.Ref != "feature/login" {
		t.Errorf("ref %q", e.Ref)
	}
	_, err = f.Directory(ctx, "api", "main", "main/main.go")
	wantCode(t, err, CodeIsFile)
	_, err = f.Directory(ctx, "empty", "main", "")
	wantCode(t, err, CodeEmptyRepository)
}

func TestRefsList(t *testing.T) {
	refs := must(setup(t).Refs(ctx, "api"))(t)
	if !slices.Equal(refs.Branches, []string{"both", "feature/login", "main"}) || !slices.Equal(refs.Tags, []string{"both", "v1.0"}) {
		t.Fatalf("%+v", refs)
	}
}

func TestFileKinds(t *testing.T) {
	f := setup(t)
	for path, kind := range map[string]string{
		"main.go": "text", "README.md": "text", "docs/logo.png": "image", "assets/icon.svg": "image",
		"assets/data.bin": "binary", "assets/large.txt": "too_large", "link": "text", "assets/page.html": "text",
	} {
		got := must(f.File(ctx, "api", "main", "main/"+path))(t)
		if got.Kind != kind || got.Size == 0 {
			t.Errorf("%s: %s, %d bytes", path, got.Kind, got.Size)
		}
		if kind == "too_large" && got.Text != "" {
			t.Error("large text was sent")
		}
	}
	_, err := f.File(ctx, "api", "main", "main/docs")
	wantCode(t, err, CodeIsDirectory)
}

func TestPullListStatesAndPaging(t *testing.T) {
	f := setup(t)
	open := must(f.Pulls(ctx, "api", "open", "", ""))(t)
	if len(open.Pulls) != 2 || open.Pulls[0].Number != 40 || open.Pulls[0].Labels[0].Name != "enhancement" || open.Pulls[0].Comments != 2 || !open.Pulls[1].Draft {
		t.Fatalf("%+v", open.Pulls)
	}
	if open.Counts != (PullCounts{2, 1, 37}) || open.NextCursor != "" || open.PrevCursor != "" {
		t.Fatalf("%+v", open)
	}
	if closed := must(f.Pulls(ctx, "api", "closed", "", ""))(t); len(closed.Pulls) != 1 || closed.Pulls[0].Number != 38 {
		t.Fatalf("%+v", closed.Pulls)
	}
	one := must(f.Pulls(ctx, "api", "merged", "", ""))(t)
	two := must(f.Pulls(ctx, "api", "merged", one.NextCursor, ""))(t)
	if len(one.Pulls) != 25 || len(two.Pulls) != 12 || one.PrevCursor != "" || two.NextCursor != "" {
		t.Fatalf("pages of %d and %d", len(one.Pulls), len(two.Pulls))
	}
	back := must(f.Pulls(ctx, "api", "merged", "", two.PrevCursor))(t)
	if len(back.Pulls) != 25 || back.Pulls[0].Number != one.Pulls[0].Number {
		t.Fatalf("previous page starts at %d", back.Pulls[0].Number)
	}
	_, err := f.Pulls(ctx, "api", "bogus", "", "")
	wantCode(t, err, CodeNotFound)
}

func TestPullTimeline(t *testing.T) {
	p := must(setup(t).Pull(ctx, "api", 40))(t)
	if p.State != "open" || p.HeadRef != "feature/login" || p.BaseRef != "main" {
		t.Fatalf("%+v", p)
	}
	var got []string
	for _, i := range p.Timeline {
		got = append(got, i.Author.Login+":"+i.Type+":"+i.Outcome)
	}
	want := []string{"grace:comment:", "grace:review:changes_requested", "grace:review:approved", "ghost:comment:"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
	th := p.Timeline[1].Threads
	if len(th) != 1 || th[0].Path != "src/login.go" || th[0].Line != 3 || len(th[0].Comments) != 2 || th[0].Comments[1].Body != "Done." {
		t.Fatalf("%+v", th)
	}
	if m := must(setup(t).Pull(ctx, "api", 3))(t); m.State != "merged" {
		t.Fatalf("state %s", m.State)
	}
}

func TestPullCommitsAndFilesReportTotals(t *testing.T) {
	f := setup(t)
	commits := must(f.PullCommits(ctx, "api", 40))(t)
	if commits.Total != 3 || commits.Commits[0].Message != "Start login" {
		t.Fatalf("%+v", commits)
	}
	files := must(f.PullFiles(ctx, "api", 40))(t)
	if len(files.Files) != 5 || files.Additions != 6 || files.Files[3].OldPath != "docs/old.md" || files.Files[4].Patch != "" {
		t.Fatalf("%+v", files)
	}

	// GitHub stops at 250 commits and 3,000 files but reports the real totals.
	f.fake.Override("/repos/acme/api/pulls/5", func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"number":5,"commits":300,"changed_files":3500}`))
	})
	many := func(n int, item func(i int) map[string]any) http.HandlerFunc {
		items := make([]map[string]any, n)
		for i := range items {
			items[i] = item(i)
		}
		return func(w http.ResponseWriter, r *http.Request) { writeJSON(w, fakegithub.Paginate(w, r, items)) }
	}
	f.fake.Override("/repos/acme/api/pulls/5/commits", many(maxPullCommits, func(i int) map[string]any {
		return map[string]any{"sha": strconv.Itoa(i)}
	}))
	f.fake.Override("/repos/acme/api/pulls/5/files", many(maxPullFiles, func(i int) map[string]any {
		return map[string]any{"filename": strconv.Itoa(i)}
	}))
	commits = must(f.PullCommits(ctx, "api", 5))(t)
	if len(commits.Commits) != 250 || commits.Total != 300 || commits.Commits[249].SHA != "249" {
		t.Fatalf("%d of %d", len(commits.Commits), commits.Total)
	}
	files = must(f.PullFiles(ctx, "api", 5))(t)
	if len(files.Files) != 3000 || files.Total != 3500 || files.Files[2999].Path != "2999" {
		t.Fatalf("%d of %d", len(files.Files), files.Total)
	}
}

func TestPullChecks(t *testing.T) {
	f := setup(t)
	checks := must(f.PullChecks(ctx, "api", 40))(t)
	if len(checks.Runs) != 1 || checks.Runs[0].ID != fakegithub.FailedRun || len(checks.Statuses) != 1 || checks.Statuses[0].URL == "" {
		t.Fatalf("%+v", checks)
	}
	if none := must(f.PullChecks(ctx, "api", 3))(t); len(none.Runs)+len(none.Statuses) != 0 {
		t.Fatalf("%+v", none)
	}
}

func TestRunFilters(t *testing.T) {
	f := setup(t)
	first := must(f.Runs(ctx, "api", RunFilter{Page: 1}))(t)
	if len(first.Runs) != 25 || first.Next != 2 || first.Runs[0].Status != "in_progress" || first.Runs[0].Conclusion != "" {
		t.Fatalf("%d runs, next %d", len(first.Runs), first.Next)
	}
	for name, tc := range map[string]struct {
		filter RunFilter
		want   int64
	}{
		"status":        {RunFilter{Status: "failure"}, fakegithub.FailedRun},
		"branch":        {RunFilter{Branch: "feature/login"}, fakegithub.FailedRun},
		"workflow file": {RunFilter{Workflow: "nightly.yml"}, fakegithub.MatrixRun},
		"workflow id":   {RunFilter{Workflow: "8"}, fakegithub.MatrixRun},
	} {
		if got := must(f.Runs(ctx, "api", tc.filter))(t); len(got.Runs) != 1 || got.Runs[0].ID != tc.want {
			t.Errorf("%s: %+v", name, got.Runs)
		}
	}
	if w := must(f.Workflows(ctx, "api"))(t); len(w) != 2 || w[0].File != "ci.yml" {
		t.Errorf("%+v", w)
	}
}

func TestRunDetail(t *testing.T) {
	f := setup(t)
	if r := must(f.Run(ctx, "api", fakegithub.MatrixRun))(t); len(r.Jobs) != 130 {
		t.Errorf("%d jobs", len(r.Jobs))
	}
	r := must(f.Run(ctx, "api", fakegithub.FailedRun))(t)
	if len(r.Jobs) != 3 || r.Jobs[1].Steps[1].Conclusion != "failure" {
		t.Errorf("%+v", r.Jobs)
	}
}

func TestLogs(t *testing.T) {
	f := setup(t)
	log := must(f.Logs(ctx, "api", fakegithub.FailedJob))(t)
	if len(log.Lines) != MaxLogLines || log.Omitted != 2000 {
		t.Fatalf("%d lines, %d omitted", len(log.Lines), log.Omitted)
	}
	if !strings.HasSuffix(log.Lines[0], "line 2001") || !strings.Contains(log.Lines[MaxLogLines-1], "TestLogin failed") {
		t.Fatalf("first %q last %q", log.Lines[0], log.Lines[MaxLogLines-1])
	}
	f.fake.Reset()
	must(f.Logs(ctx, "api", fakegithub.FailedJob))(t)
	if len(f.fake.Requests()) != 0 {
		t.Error("log was not cached")
	}
	_, err := f.Logs(ctx, "api", fakegithub.RunningJob)
	wantCode(t, err, CodeLogNotReady)
	f.fake.Override("/repos/acme/api/actions/jobs/10291/logs", func(w http.ResponseWriter, _ *http.Request) {
		fakegithub.Fail(w, 410, "Gone")
	})
	_, err = f.Logs(ctx, "api", 10291)
	wantCode(t, err, CodeLogExpired)
}

func TestTailOverlongLine(t *testing.T) {
	log, _, err := tail(strings.NewReader("a\n"+strings.Repeat("x", 100_000)+"\nb"), 10)
	if err != nil || len(log.Lines) != 3 || log.Lines[2] != "b" || len(log.Lines[1]) > maxLineLength {
		t.Fatalf("%d lines, %v", len(log.Lines), err)
	}
}
