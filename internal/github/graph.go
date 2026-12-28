package github

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"

	gh "github.com/google/go-github/v88/github"
	"go.yaml.in/yaml/v3"

	"octoview/internal/cache"
)

// Graph shows how the jobs of a run depend on each other. GitHub's API does
// not report this, so it is read from the workflow file.
type Graph struct {
	File  string      `json:"file"`
	Nodes []GraphNode `json:"nodes"`
}

// Kinds of graph nodes. A matrix or a called workflow can have many jobs.
const (
	KindJob      = "job"
	KindMatrix   = "matrix"
	KindWorkflow = "workflow"
)

// GraphNode is one entry under "jobs" in the workflow file.
type GraphNode struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Kind  string   `json:"kind"`
	Needs []string `json:"needs"`
	// Jobs has the ids of the run's jobs that belong here. It is empty until
	// GitHub creates them.
	Jobs []int64 `json:"jobs"`
}

type workflowJob struct {
	id, name string
	needs    []string
	matrix   bool
	uses     string // the called workflow, or ""
	pattern  *regexp.Regexp
	literal  int // length of the fixed part of the name
}

// workflowJobs reads the jobs of a workflow file. It returns none when the
// file does not exist, which is normal for workflows GitHub generates.
func (c *Client) workflowJobs(ctx context.Context, repo, sha, path string) ([]workflowJob, error) {
	// The path can end in "@ref".
	path, _, _ = strings.Cut(path, "@")
	if sha == "" || !strings.HasPrefix(path, ".github/workflows/") {
		return nil, nil
	}
	entry, err := c.cache.Do(ctx, "workflow:"+repo+"/"+sha+"/"+path, cache.Forever, func(ctx context.Context, _ *cache.Entry) (cache.Entry, error) {
		file, _, _, err := c.gh.Repositories.GetContents(ctx, c.org, repo, path, &gh.RepositoryContentGetOptions{Ref: sha})
		if err = mapError(err); hasCode(err, CodeNotFound) {
			return cache.Entry{Value: []workflowJob(nil)}, nil
		}
		if err != nil {
			return cache.Entry{}, err
		}
		text, err := file.GetContent()
		if err != nil {
			return cache.Entry{}, err
		}
		jobs, err := parseWorkflow([]byte(text))
		if err != nil {
			jobs = nil // the file will not change, so do not read it again
		}
		return cache.Entry{Value: jobs, Size: int64(len(text))}, nil
	})
	if err != nil {
		return nil, err
	}
	return entry.Value.([]workflowJob), nil
}

func parseWorkflow(text []byte) ([]workflowJob, error) {
	var file struct {
		Jobs yaml.Node `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(text, &file); err != nil {
		return nil, err
	}
	if file.Jobs.Kind != yaml.MappingNode {
		return nil, errors.New("no jobs")
	}
	var jobs []workflowJob
	for i := 0; i+1 < len(file.Jobs.Content); i += 2 { // key, value, key, value
		var body struct {
			Name     string    `yaml:"name"`
			Uses     string    `yaml:"uses"`
			Needs    yaml.Node `yaml:"needs"`
			Strategy struct {
				Matrix yaml.Node `yaml:"matrix"`
			} `yaml:"strategy"`
		}
		if err := file.Jobs.Content[i+1].Decode(&body); err != nil {
			return nil, err
		}
		j := workflowJob{id: file.Jobs.Content[i].Value, name: body.Name, uses: body.Uses, matrix: !body.Strategy.Matrix.IsZero()}
		if j.name == "" {
			j.name = j.id
		}
		switch body.Needs.Kind {
		case 0:
		case yaml.ScalarNode:
			if body.Needs.Value != "" {
				j.needs = []string{body.Needs.Value}
			}
		default:
			if err := body.Needs.Decode(&j.needs); err != nil {
				return nil, err
			}
		}
		slices.Sort(j.needs)
		j.needs = slices.Compact(j.needs)
		j.compile()
		jobs = append(jobs, j)
	}
	return jobs, checkNeeds(jobs)
}

// checkNeeds rejects unknown jobs and cycles, which would have no layout.
func checkNeeds(jobs []workflowJob) error {
	done := map[string]bool{}
	for len(done) < len(jobs) {
		before := len(done)
		for _, j := range jobs {
			if !slices.ContainsFunc(j.needs, func(id string) bool { return !done[id] }) {
				done[j.id] = true
			}
		}
		if len(done) == before {
			return errors.New("needs has an unknown job or a cycle")
		}
	}
	return nil
}

var expression = regexp.MustCompile(`(?s)\$\{\{.*?\}\}`)

// compile builds the pattern for the names GitHub gives to the run's jobs:
// "test", "test (linux, 20)" in a matrix, "deploy / upload" in a called
// workflow. Expressions can have any value.
func (j *workflowJob) compile() {
	fixed := expression.Split(j.name, -1)
	for i, part := range fixed {
		j.literal += len(part)
		fixed[i] = regexp.QuoteMeta(part)
	}
	pattern := strings.Join(fixed, ".*")
	if j.matrix {
		pattern += `( \(.*)?` // GitHub cuts long names, so ")" can be missing
	}
	if j.uses != "" {
		pattern += `( / .*)?`
	}
	j.pattern = regexp.MustCompile(`(?s)^` + pattern + `$`)
}

// calledJobs returns a function that reads the jobs of a called workflow, at
// the commit the run used. It returns none if the file cannot be read.
func (c *Client) calledJobs(ctx context.Context, repo string, r *gh.WorkflowRun) func(uses string) []workflowJob {
	return func(uses string) []workflowJob {
		if path, local := strings.CutPrefix(uses, "./"); local {
			jobs, _ := c.workflowJobs(ctx, repo, r.GetHeadSHA(), path)
			return jobs
		}
		for _, w := range r.ReferencedWorkflows {
			// owner/repository/.github/workflows/file.yml@ref
			parts := strings.SplitN(w.GetPath(), "/", 3)
			if w.GetPath() == uses && len(parts) == 3 && strings.EqualFold(parts[0], c.org) {
				jobs, _ := c.workflowJobs(ctx, parts[1], w.GetSHA(), parts[2])
				return jobs
			}
		}
		return nil
	}
}

// buildGraph assigns each job of the run to a workflow job by name. It
// returns nil if any assignment is unsure, because a wrong graph is worse
// than none.
func buildGraph(path string, defs []workflowJob, jobs []Job, called func(uses string) []workflowJob) *Graph {
	if len(defs) == 0 {
		return nil
	}
	g := &Graph{File: fileName(path)}
	for _, d := range defs {
		n := GraphNode{ID: d.id, Name: d.name, Kind: KindJob, Needs: append([]string{}, d.needs...), Jobs: []int64{}}
		switch {
		case d.uses != "":
			n.Kind = KindWorkflow
		case d.matrix:
			n.Kind = KindMatrix
		}
		g.Nodes = append(g.Nodes, n)
	}
	count := map[string]int{}
	for _, d := range defs {
		count[d.name]++
	}
	names := map[int64]string{}
	shared := map[string][]Job{} // jobs of callers with one name
	for _, job := range jobs {
		names[job.ID] = job.Name
		var best []int
		for i, d := range defs {
			if !d.pattern.MatchString(job.Name) || len(best) > 0 && d.literal < defs[best[0]].literal {
				continue
			}
			if len(best) > 0 && d.literal > defs[best[0]].literal {
				best = best[:0]
			}
			best = append(best, i)
		}
		if len(best) == 0 {
			return nil
		}
		first := defs[best[0]]
		if len(best) > 1 {
			for _, i := range best {
				if d := defs[i]; d.uses == "" || d.matrix || d.name != first.name || expression.MatchString(d.name) {
					return nil
				}
			}
			shared[first.name] = append(shared[first.name], job)
			continue
		}
		n := &g.Nodes[best[0]]
		if n.Kind == KindJob && len(n.Jobs) > 0 {
			return nil
		}
		n.Jobs = append(n.Jobs, job.ID)
	}
	for name, jobs := range shared {
		if !assignInOrder(g, defs, name, jobs, called) {
			return nil
		}
	}
	for i := range g.Nodes {
		n := &g.Nodes[i]
		if count[n.Name] > 1 {
			n.Name = n.ID // to tell them apart
			continue
		}
		if !expression.MatchString(n.Name) {
			continue
		}
		if n.Kind == KindJob && len(n.Jobs) == 1 {
			n.Name = names[n.Jobs[0]]
		} else {
			n.Name = n.ID
		}
	}
	return g
}

// assignInOrder handles callers with the same name, such as a release and a
// deploy both named "app". It works when each needs the one before: their jobs
// then start in that order. The names inside the called files confirm it.
func assignInOrder(g *Graph, defs []workflowJob, name string, jobs []Job, called func(uses string) []workflowJob) bool {
	above := ancestors(defs)
	var order []int
	for i, d := range defs {
		if d.name == name {
			order = append(order, i)
		}
	}
	slices.SortFunc(order, func(a, b int) int { return len(above[defs[a].id]) - len(above[defs[b].id]) })
	for i := 1; i < len(order); i++ {
		if !above[defs[order[i]].id][defs[order[i-1]].id] {
			return false // they can run at the same time
		}
	}
	slices.SortStableFunc(jobs, func(a, b Job) int {
		if a.StartedAt != nil && b.StartedAt != nil {
			if c := a.StartedAt.Compare(*b.StartedAt); c != 0 {
				return c
			}
		}
		return cmp.Compare(a.ID, b.ID)
	})
	for _, i := range order {
		if len(jobs) == 0 {
			break // not started yet
		}
		n := &g.Nodes[i]
		if jobs[0].Name == name { // a skipped caller has one job with its own name
			n.Jobs = append(n.Jobs, jobs[0].ID)
			jobs = jobs[1:]
			continue
		}
		inner := called(defs[i].uses)
		used := map[string]bool{}
		for len(jobs) > 0 {
			rest, _ := strings.CutPrefix(jobs[0].Name, name+" / ")
			at := slices.IndexFunc(inner, func(d workflowJob) bool {
				return (d.matrix || d.uses != "" || !used[d.id]) && d.pattern.MatchString(rest)
			})
			if at < 0 {
				break
			}
			used[inner[at].id] = true
			n.Jobs = append(n.Jobs, jobs[0].ID)
			jobs = jobs[1:]
		}
		if len(n.Jobs) == 0 {
			return false
		}
	}
	return len(jobs) == 0
}

// ancestors returns everything each job needs, directly or not.
func ancestors(defs []workflowJob) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for len(out) < len(defs) { // ends, because checkNeeds found no cycle
		for _, d := range defs {
			if slices.ContainsFunc(d.needs, func(id string) bool { return out[id] == nil }) {
				continue
			}
			all := map[string]bool{}
			for _, id := range d.needs {
				all[id] = true
				maps.Copy(all, out[id])
			}
			out[d.id] = all
		}
	}
	return out
}

// singleJobGraph is for a run without a workflow file in its repository. With
// one job and nothing left to run, there are no dependencies to know.
func singleJobGraph(path string, job Job) *Graph {
	return &Graph{File: fileName(path), Nodes: []GraphNode{{ID: job.Name, Name: job.Name, Kind: KindJob, Needs: []string{}, Jobs: []int64{job.ID}}}}
}

func fileName(path string) string {
	path, _, _ = strings.Cut(path, "@")
	return path[strings.LastIndexByte(path, '/')+1:]
}
