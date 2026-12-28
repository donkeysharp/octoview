package github

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	gh "github.com/google/go-github/v88/github"
	"golang.org/x/sync/errgroup"

	"octoview/internal/cache"
)

const (
	runsPerPage = 25
	// MaxLogLines is how much of a log's end is kept.
	MaxLogLines   = 10_000
	maxLineLength = 16 << 10
)

type Workflow struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	File string `json:"file"`
}

func (c *Client) Workflows(ctx context.Context, repo string) ([]Workflow, error) {
	list, err := all(withTTL(ctx, ttlRefs), func(ctx context.Context, o gh.ListOptions) ([]*gh.Workflow, *gh.Response, error) {
		page, resp, err := c.gh.Actions.ListWorkflows(ctx, c.org, repo, &o)
		if err != nil {
			return nil, resp, err
		}
		return page.Workflows, resp, nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]Workflow, 0, len(list))
	for _, w := range list {
		file := w.GetPath()
		out = append(out, Workflow{w.GetID(), w.GetName(), file[strings.LastIndexByte(file, '/')+1:]})
	}
	return out, nil
}

type Run struct {
	ID         int64      `json:"id"`
	Title      string     `json:"title"`
	Workflow   string     `json:"workflow"`
	Number     int        `json:"number"`
	Attempt    int        `json:"attempt"`
	Status     string     `json:"status"`
	Conclusion string     `json:"conclusion"`
	Branch     string     `json:"branch"`
	SHA        string     `json:"sha"`
	Event      string     `json:"event"`
	Actor      User       `json:"actor"`
	StartedAt  *time.Time `json:"startedAt"`
	UpdatedAt  *time.Time `json:"updatedAt"`
	HTMLURL    string     `json:"htmlUrl"`
}

func run(r *gh.WorkflowRun) Run {
	return Run{
		ID: r.GetID(), Title: r.GetDisplayTitle(), Workflow: r.GetName(), Number: r.GetRunNumber(),
		Attempt: r.GetRunAttempt(), Status: r.GetStatus(), Conclusion: r.GetConclusion(),
		Branch: r.GetHeadBranch(), SHA: r.GetHeadSHA(), Event: r.GetEvent(), Actor: user(r.Actor),
		StartedAt: timePtr(r.RunStartedAt), UpdatedAt: timePtr(r.UpdatedAt), HTMLURL: r.GetHTMLURL(),
	}
}

type RunPage struct {
	Runs []Run `json:"runs"`
	Next int   `json:"nextPage"` // 0 when this is the last page
}

type RunFilter struct {
	Workflow string // file name or id
	Branch   string
	Status   string
	Page     int
}

func (c *Client) Runs(ctx context.Context, repo string, f RunFilter) (RunPage, error) {
	ctx = withTTL(ctx, ttlRuns)
	opts := &gh.ListWorkflowRunsOptions{
		Branch: f.Branch, Status: f.Status, ExcludePullRequests: true,
		ListOptions: gh.ListOptions{Page: f.Page, PerPage: runsPerPage},
	}
	var list *gh.WorkflowRuns
	var resp *gh.Response
	var err error
	if f.Workflow != "" {
		// The file name parameter also accepts an id.
		list, resp, err = c.gh.Actions.ListWorkflowRunsByFileName(ctx, c.org, repo, url.PathEscape(f.Workflow), opts)
	} else {
		list, resp, err = c.gh.Actions.ListRepositoryWorkflowRuns(ctx, c.org, repo, opts)
	}
	if err != nil {
		return RunPage{}, mapError(err)
	}
	page := RunPage{Runs: make([]Run, 0, len(list.WorkflowRuns)), Next: resp.NextPage}
	for _, r := range list.WorkflowRuns {
		page.Runs = append(page.Runs, run(r))
	}
	return page, nil
}

type Step struct {
	Number      int64      `json:"number"`
	Name        string     `json:"name"`
	Status      string     `json:"status"`
	Conclusion  string     `json:"conclusion"`
	StartedAt   *time.Time `json:"startedAt"`
	CompletedAt *time.Time `json:"completedAt"`
}

type Job struct {
	ID          int64      `json:"id"`
	RunID       int64      `json:"runId"`
	Name        string     `json:"name"`
	Status      string     `json:"status"`
	Conclusion  string     `json:"conclusion"`
	StartedAt   *time.Time `json:"startedAt"`
	CompletedAt *time.Time `json:"completedAt"`
	Steps       []Step     `json:"steps"`
	HTMLURL     string     `json:"htmlUrl"`
}

func job(j *gh.WorkflowJob) Job {
	out := Job{
		ID: j.GetID(), RunID: j.GetRunID(), Name: j.GetName(), Status: j.GetStatus(), Conclusion: j.GetConclusion(),
		StartedAt: timePtr(j.StartedAt), CompletedAt: timePtr(j.CompletedAt), Steps: []Step{}, HTMLURL: j.GetHTMLURL(),
	}
	for _, s := range j.Steps {
		out.Steps = append(out.Steps, Step{
			s.GetNumber(), s.GetName(), s.GetStatus(), s.GetConclusion(), timePtr(s.StartedAt), timePtr(s.CompletedAt),
		})
	}
	return out
}

type RunDetail struct {
	Run
	Jobs []Job `json:"jobs"`
	// Graph is nil when the workflow file cannot be read or matched.
	Graph *Graph `json:"graph"`
}

func (c *Client) Run(ctx context.Context, repo string, id int64) (RunDetail, error) {
	ctx = withTTL(ctx, ttlRuns)
	r, _, err := c.gh.Actions.GetWorkflowRunByID(ctx, c.org, repo, id)
	if err != nil {
		return RunDetail{}, mapError(err)
	}
	var jobs []*gh.WorkflowJob
	var defs []workflowJob
	var defsErr error
	var g errgroup.Group
	g.Go(func() (err error) {
		jobs, err = all(ctx, func(ctx context.Context, o gh.ListOptions) ([]*gh.WorkflowJob, *gh.Response, error) {
			page, resp, err := c.gh.Actions.ListWorkflowJobs(ctx, c.org, repo, id, &gh.ListWorkflowJobsOptions{Filter: "latest", ListOptions: o})
			if err != nil {
				return nil, resp, err
			}
			return page.Jobs, resp, nil
		})
		return err
	})
	g.Go(func() error {
		// The page works without the graph, so a failure here is not fatal.
		defs, defsErr = c.workflowJobs(ctx, repo, r.GetHeadSHA(), r.GetPath())
		return nil
	})
	if err := g.Wait(); err != nil {
		return RunDetail{}, err
	}
	out := RunDetail{Run: run(r), Jobs: make([]Job, 0, len(jobs))}
	for _, j := range jobs {
		out.Jobs = append(out.Jobs, job(j))
	}
	if defsErr == nil && defs == nil && len(out.Jobs) == 1 && out.Status == "completed" {
		out.Graph = singleJobGraph(r.GetPath(), out.Jobs[0])
	} else {
		out.Graph = buildGraph(r.GetPath(), defs, out.Jobs, c.calledJobs(ctx, repo, r))
	}
	return out, nil
}

func (c *Client) Job(ctx context.Context, repo string, id int64) (Job, error) {
	j, _, err := c.gh.Actions.GetWorkflowJobByID(withTTL(ctx, ttlRuns), c.org, repo, id)
	if err != nil {
		return Job{}, mapError(err)
	}
	return job(j), nil
}

type Log struct {
	Lines []string `json:"lines"`
	// Omitted is how many earlier lines were dropped.
	Omitted int `json:"omitted"`
}

func (c *Client) Logs(ctx context.Context, repo string, id int64) (Log, error) {
	j, err := c.Job(ctx, repo, id)
	if err != nil {
		return Log{}, err
	}
	if j.Status != "completed" {
		return Log{}, newError(CodeLogNotReady, "The log appears when the job completes.")
	}
	entry, err := c.cache.Do(ctx, fmt.Sprintf("log:%s/%d", repo, id), ttlLogs, func(ctx context.Context, _ *cache.Entry) (cache.Entry, error) {
		log, size, err := c.download(ctx, repo, id)
		return cache.Entry{Value: log, Size: size}, err
	})
	if err != nil {
		return Log{}, mapError(err)
	}
	return entry.Value.(Log), nil
}

func (c *Client) download(ctx context.Context, repo string, id int64) (Log, int64, error) {
	address := c.gh.BaseURL() + "repos/" + c.org + "/" + repo + "/actions/jobs/" + itoa(id) + "/logs"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return Log{}, 0, err
	}
	resp, err := c.api.Do(req)
	if err != nil {
		return Log{}, 0, err
	}
	resp.Body.Close()
	expired := newError(CodeLogExpired, "This log has expired or was deleted.")
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return Log{}, 0, expired
	case resp.StatusCode/100 != 3:
		return Log{}, 0, statusError(resp.StatusCode, fmt.Errorf("log redirect status %d", resp.StatusCode))
	}
	target, err := absolute(resp.Header.Get("Location"))
	if err != nil {
		return Log{}, 0, err
	}
	req, err = http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return Log{}, 0, errors.New("invalid log address")
	}
	resp, err = c.plain.Do(req)
	if err != nil {
		// The address is signed, so keep it out of messages.
		return Log{}, 0, statusError(0, errors.New("log download failed"))
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return Log{}, 0, expired
	}
	if resp.StatusCode != http.StatusOK {
		return Log{}, 0, statusError(0, fmt.Errorf("log download status %d", resp.StatusCode))
	}
	return tail(resp.Body, MaxLogLines)
}

// tail reads r to the end and keeps the last n lines.
func tail(r io.Reader, n int) (Log, int64, error) {
	br := bufio.NewReaderSize(r, maxLineLength)
	ring := make([]string, 0, min(n, 1024))
	total := 0
	for {
		line, more, err := br.ReadLine()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Log{}, 0, err
		}
		if total == 0 {
			line = bytes.TrimPrefix(line, []byte("\uFEFF"))
		}
		text := validText(line)
		for more && err == nil { // drop the rest of an overlong line
			_, more, err = br.ReadLine()
		}
		if len(ring) < n {
			ring = append(ring, text)
		} else {
			ring[total%n] = text
		}
		total++
	}
	log := Log{Lines: ring}
	if total > n {
		log.Omitted = total - n
		at := total % n
		log.Lines = append(append(make([]string, 0, n), ring[at:]...), ring[:at]...)
	}
	var size int64
	for _, l := range log.Lines {
		size += int64(len(l)) + 16
	}
	return log, size, nil
}

func absolute(u string) (string, error) {
	p, err := url.Parse(u)
	if err != nil || !p.IsAbs() {
		return "", errors.New("redirect is not an absolute URL")
	}
	return u, nil
}
