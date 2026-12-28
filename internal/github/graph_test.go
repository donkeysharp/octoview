package github

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	gh "github.com/google/go-github/v88/github"

	"octoview/internal/fakegithub"
)

// describe writes each node as "id=name[kind]<needs>:number of jobs".
func describe(g *Graph) []string {
	if g == nil {
		return nil
	}
	out := []string{}
	for _, n := range g.Nodes {
		out = append(out, n.ID+"="+n.Name+"["+n.Kind+"]<"+strings.Join(n.Needs, ",")+">:"+itoa(int64(len(n.Jobs))))
	}
	return out
}

func TestRunGraph(t *testing.T) {
	f := setup(t)
	for id, want := range map[int64][]string{
		fakegithub.FailedRun:  {"build=build[job]<>:1", "test=test[job]<build>:1", "deploy=deploy[job]<test>:1"},
		fakegithub.RunningRun: {"build=build[job]<>:1", "test=test[job]<build>:1", "deploy=deploy[job]<test>:0"},
		fakegithub.MatrixRun:  {"matrix=matrix[matrix]<>:130", "report=report[job]<matrix>:0"},
		fakegithub.ReleaseRun: {
			"build=Build main[job]<>:1", "lint=lint[job]<>:1", "test=test[matrix]<build>:3", "e2e=e2e[job]<build>:1", "docs=docs[job]<build>:1",
			"deploy=deploy[workflow]<build,e2e,lint,test>:2", "notify=notify[job]<deploy,docs>:1",
		},
	} {
		if got := describe(must(f.Run(ctx, "api", id))(t).Graph); !slices.Equal(got, want) {
			t.Errorf("%d: got %q", id, got)
		}
	}
}

func TestRunWithoutWorkflowFile(t *testing.T) {
	const path = "/repos/acme/api/contents/.github/workflows/ci.yml"
	for _, status := range []int{403, 404, 500} {
		f := setup(t)
		f.fake.Override(path, func(w http.ResponseWriter, _ *http.Request) { fakegithub.Fail(w, status, "no") })
		if r := must(f.Run(ctx, "api", fakegithub.FailedRun))(t); r.Graph != nil || len(r.Jobs) != 3 {
			t.Errorf("%d: %+v", status, r)
		}
		f.fake.Reset()
		must(f.Run(ctx, "api", fakegithub.FailedRun))(t)
		read := slices.ContainsFunc(f.fake.Requests(), func(r fakegithub.Request) bool { return r.Path == path })
		// A missing file stays missing at that commit. Other failures can pass.
		if read != (status != 404) {
			t.Errorf("%d: read again: %v", status, read)
		}
	}
}

func TestGraphMatching(t *testing.T) {
	for name, tc := range map[string]struct {
		yaml string
		jobs []string
		want []string
	}{
		"longest fixed name wins": {
			"jobs: {a: {name: '${{ matrix.x }}', strategy: {matrix: {x: [1]}}}, b: {name: 'Unit ${{ matrix.x }}', strategy: {matrix: {x: [1]}}}}",
			[]string{"Lint", "Unit go"}, []string{"a=a[matrix]<>:1", "b=b[matrix]<>:1"},
		},
		"cut name":                {"jobs: {a: {strategy: {matrix: {x: [1]}}}}", []string{"a (very long..."}, []string{"a=a[matrix]<>:1"}},
		"matrix of workflows":     {"jobs: {a: {uses: ./x.yml, strategy: {matrix: {x: [1]}}}}", []string{"a (1) / b", "a (2) / b"}, []string{"a=a[workflow]<>:2"}},
		"anchors":                 {"jobs: {a: &a {needs: []}, b: *a}", []string{"a"}, []string{"a=a[job]<>:1", "b=b[job]<>:0"}},
		"two jobs with one name":  {"jobs: {a: {name: x}, b: {name: x}}", []string{"x"}, nil},
		"job not in the file":     {"jobs: {a: {}}", []string{"b"}, nil},
		"same job twice":          {"jobs: {a: {}}", []string{"a", "a"}, nil},
		"unknown need":            {"jobs: {a: {needs: b}}", nil, nil},
		"cycle":                   {"jobs: {a: {needs: b}, b: {needs: a}}", nil, nil},
		"invalid file":            {"jobs: [", nil, nil},
		"no jobs":                 {"on: push", nil, nil},
		"needs of the wrong type": {"jobs: {a: {needs: {b: 1}}}", nil, nil},
	} {
		defs, err := parseWorkflow([]byte(tc.yaml))
		if err != nil {
			defs = nil
		}
		var jobs []Job
		for i, n := range tc.jobs {
			jobs = append(jobs, Job{ID: int64(i + 1), Name: n})
		}
		if got := describe(buildGraph(".github/workflows/x.yml", defs, jobs, nil)); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %q", name, got)
		}
	}
}

func TestCallersWithOneName(t *testing.T) {
	// The shape of a real deployment: two callers use the same file.
	chain := `jobs:
  before: {name: app, uses: dns}
  release: {name: app, needs: before, uses: release}
  deploy: {name: app, needs: release, uses: deploy}
  after: {name: app, needs: deploy, uses: dns}`
	files := map[string]string{"dns": "jobs: {switch: {}}", "release": "jobs: {release: {}}", "deploy": "jobs: {plan: {}, apply: {needs: plan}}"}
	called := func(uses string) []workflowJob {
		jobs, _ := parseWorkflow([]byte(files[uses]))
		return jobs
	}
	all := []string{"app / switch", "app / release", "app / plan", "app / apply", "app / switch"}
	for name, tc := range map[string]struct {
		yaml string
		jobs []string // in the order they started
		want [][]int64
	}{
		"complete":          {chain, all, [][]int64{{1}, {2}, {3, 4}, {5}}},
		"in progress":       {chain, all[:3], [][]int64{{1}, {2}, {3}, {}}},
		"first was skipped": {chain, append([]string{"app"}, all[1:]...), [][]int64{{1}, {2}, {3, 4}, {5}}},
		"rest was skipped":  {chain, []string{"app / switch", "app", "app", "app"}, [][]int64{{1}, {2}, {3}, {4}}},
		"wrong order":       {chain, []string{"app / release", "app / switch"}, nil},
		"unknown job":       {chain, []string{"app / switch", "app / other"}, nil},
		"parallel":          {"jobs: {a: {name: app, uses: dns}, b: {name: app, uses: release}}", []string{"app / switch"}, nil},
		"unreadable file":   {"jobs: {a: {name: app, uses: x}, b: {name: app, uses: x, needs: a}}", []string{"app / switch"}, nil},
	} {
		defs := must(parseWorkflow([]byte(tc.yaml)))(t)
		var jobs []Job
		for i, n := range tc.jobs {
			start := time.Unix(int64(i), 0)
			jobs = append(jobs, Job{ID: int64(i + 1), Name: n, StartedAt: &start})
		}
		slices.Reverse(jobs) // GitHub's order does not matter
		g := buildGraph("x.yml", defs, jobs, called)
		if (g == nil) != (tc.want == nil) {
			t.Errorf("%s: got %+v", name, g)
			continue
		}
		for i := range tc.want {
			if g.Nodes[i].Name != g.Nodes[i].ID {
				t.Errorf("%s: name %q is not unique", name, g.Nodes[i].Name)
			}
			if !slices.Equal(g.Nodes[i].Jobs, tc.want[i]) {
				t.Errorf("%s: %s has %v", name, g.Nodes[i].ID, g.Nodes[i].Jobs)
			}
		}
	}
}

func TestCalledFileIsReadAtTheUsedCommit(t *testing.T) {
	f := setup(t)
	var refs []string
	f.fake.Override("/repos/acme/shared/contents/.github/workflows/x.yml", func(w http.ResponseWriter, r *http.Request) {
		refs = append(refs, r.URL.Query().Get("ref"))
		writeJSON(w, map[string]any{"type": "file", "content": "jobs: {a: {}}"})
	})
	path, other, sha := "acme/shared/.github/workflows/x.yml@v1", "elsewhere/shared/.github/workflows/x.yml@v1", "abc"
	called := f.calledJobs(ctx, "api", &gh.WorkflowRun{ReferencedWorkflows: []*gh.ReferencedWorkflow{{Path: &path, SHA: &sha}, {Path: &other, SHA: &sha}}})
	if jobs := called(path); len(jobs) != 1 || !slices.Equal(refs, []string{"abc"}) {
		t.Errorf("%v, refs %v", jobs, refs)
	}
	f.fake.Reset()
	if jobs := called(other); jobs != nil || len(f.fake.Requests()) != 0 {
		t.Error("read another organization")
	}
}

func TestSingleJobWithoutWorkflowFile(t *testing.T) {
	f := setup(t)
	f.fake.Override("/repos/acme/api/contents/.github/workflows/ci.yml", func(w http.ResponseWriter, _ *http.Request) { fakegithub.Fail(w, 404, "no") })
	if got := describe(must(f.Run(ctx, "api", 1020))(t).Graph); !slices.Equal(got, []string{"build=build[job]<>:1"}) {
		t.Errorf("got %q", got)
	}
}
