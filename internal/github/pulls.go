package github

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	gh "github.com/google/go-github/v88/github"
	"golang.org/x/sync/errgroup"

	"octoview/internal/cache"
)

const (
	maxPullCommits = 250
	maxPullFiles   = 3000
	pullsPerPage   = 25
)

type Label struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

type PullSummary struct {
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	State     string    `json:"state"` // open, closed, or merged
	Draft     bool      `json:"draft"`
	Author    User      `json:"author"`
	Labels    []Label   `json:"labels"`
	Comments  int       `json:"comments"`
	CreatedAt time.Time `json:"createdAt"`
}

type PullCounts struct {
	Open   int `json:"open"`
	Closed int `json:"closed"`
	Merged int `json:"merged"`
}

type PullPage struct {
	Pulls  []PullSummary `json:"pulls"`
	Counts PullCounts    `json:"counts"`
	// Cursors are empty when there is no such page.
	NextCursor string `json:"nextCursor"`
	PrevCursor string `json:"prevCursor"`
}

const pullsQuery = `query($owner: String!, $name: String!, $states: [PullRequestState!], $first: Int, $after: String, $last: Int, $before: String) {
  repository(owner: $owner, name: $name) {
    open: pullRequests(states: OPEN) { totalCount }
    closed: pullRequests(states: CLOSED) { totalCount }
    merged: pullRequests(states: MERGED) { totalCount }
    page: pullRequests(states: $states, first: $first, after: $after, last: $last, before: $before, orderBy: {field: CREATED_AT, direction: DESC}) {
      pageInfo { hasNextPage hasPreviousPage startCursor endCursor }
      nodes {
        number title state isDraft createdAt
        author { login avatarUrl }
        labels(first: 20) { nodes { name color } }
        comments { totalCount }
      }
    }
  }
}`

type count struct {
	TotalCount int `json:"totalCount"`
}

type pullsResult struct {
	Repository *struct {
		Open, Closed, Merged count
		Page                 struct {
			PageInfo struct {
				HasNextPage, HasPreviousPage bool
				StartCursor, EndCursor       string
			}
			Nodes []struct {
				Number    int
				Title     string
				State     string
				IsDraft   bool
				CreatedAt time.Time
				Author    *User
				Labels    *struct{ Nodes []Label }
				Comments  count
			}
		}
	}
}

// Pulls lists pull requests, newest first. At most one of after and before
// may be set.
func (c *Client) Pulls(ctx context.Context, repo, state, after, before string) (PullPage, error) {
	states := map[string]string{"open": "OPEN", "closed": "CLOSED", "merged": "MERGED"}
	if states[state] == "" {
		return PullPage{}, notFound()
	}
	vars := map[string]any{"owner": c.org, "name": repo, "states": []string{states[state]}}
	if before != "" {
		vars["last"], vars["before"] = pullsPerPage, before
	} else {
		vars["first"] = pullsPerPage
		if after != "" {
			vars["after"] = after
		}
	}
	var result pullsResult
	if err := c.graphQL(ctx, pullsQuery, vars, &result); err != nil {
		return PullPage{}, err
	}
	if result.Repository == nil {
		return PullPage{}, notFound()
	}
	r := result.Repository
	page := PullPage{
		Pulls:  make([]PullSummary, 0, len(r.Page.Nodes)),
		Counts: PullCounts{r.Open.TotalCount, r.Closed.TotalCount, r.Merged.TotalCount},
	}
	for _, n := range r.Page.Nodes {
		p := PullSummary{
			Number: n.Number, Title: n.Title, State: state, Draft: n.IsDraft,
			Author: User{Login: "ghost"}, Labels: []Label{},
			Comments: n.Comments.TotalCount, CreatedAt: n.CreatedAt,
		}
		if n.Author != nil {
			p.Author = *n.Author
		}
		if n.Labels != nil && n.Labels.Nodes != nil {
			p.Labels = n.Labels.Nodes
		}
		page.Pulls = append(page.Pulls, p)
	}
	if r.Page.PageInfo.HasNextPage {
		page.NextCursor = r.Page.PageInfo.EndCursor
	}
	if r.Page.PageInfo.HasPreviousPage {
		page.PrevCursor = r.Page.PageInfo.StartCursor
	}
	return page, nil
}

func (c *Client) graphQL(ctx context.Context, query string, vars map[string]any, out any) error {
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		return err
	}
	entry, err := c.cache.Do(ctx, "graphql:"+string(body), ttlPull, func(ctx context.Context, _ *cache.Entry) (cache.Entry, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.gh.BaseURL()+"graphql", bytes.NewReader(body))
		if err != nil {
			return cache.Entry{}, err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.api.Do(req)
		if err != nil {
			return cache.Entry{}, mapError(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return cache.Entry{}, statusError(resp.StatusCode, fmt.Errorf("graphql status %d", resp.StatusCode))
		}
		var reply struct {
			Data   json.RawMessage
			Errors []struct{ Type, Message string }
		}
		if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
			return cache.Entry{}, statusError(0, err)
		}
		if len(reply.Errors) > 0 {
			first := reply.Errors[0]
			cause := fmt.Errorf("graphql %s: %s", first.Type, first.Message)
			switch first.Type {
			case "RATE_LIMITED", "RATE_LIMIT":
				return cache.Entry{}, c.gate.closeUntil(c.gate.resetTime(resp.Header))
			case "NOT_FOUND":
				return cache.Entry{}, statusError(http.StatusNotFound, cause)
			case "FORBIDDEN", "INSUFFICIENT_SCOPES":
				return cache.Entry{}, statusError(http.StatusForbidden, cause)
			}
			return cache.Entry{}, statusError(0, cause)
		}
		return cache.Entry{Value: []byte(reply.Data), Size: int64(len(reply.Data))}, nil
	})
	if err != nil {
		return mapError(err)
	}
	return json.Unmarshal(entry.Value.([]byte), out)
}

type Comment struct {
	ID        int64      `json:"id"`
	Author    User       `json:"author"`
	Body      string     `json:"body"`
	CreatedAt *time.Time `json:"createdAt"`
}

// Thread is a review comment on code with its replies.
type Thread struct {
	Path     string    `json:"path"`
	Line     int       `json:"line"`
	DiffHunk string    `json:"diffHunk"`
	Comments []Comment `json:"comments"`
}

// TimelineItem is a comment or a review.
type TimelineItem struct {
	Comment
	Type    string   `json:"type"`    // comment or review
	Outcome string   `json:"outcome"` // approved, changes_requested, commented, or dismissed
	Threads []Thread `json:"threads"`
}

type Pull struct {
	Number       int            `json:"number"`
	Title        string         `json:"title"`
	State        string         `json:"state"`
	Draft        bool           `json:"draft"`
	Author       User           `json:"author"`
	Body         string         `json:"body"`
	CreatedAt    *time.Time     `json:"createdAt"`
	BaseRef      string         `json:"baseRef"`
	HeadRef      string         `json:"headRef"`
	HeadSHA      string         `json:"headSha"`
	Labels       []Label        `json:"labels"`
	Commits      int            `json:"commits"`
	ChangedFiles int            `json:"changedFiles"`
	Additions    int            `json:"additions"`
	Deletions    int            `json:"deletions"`
	HTMLURL      string         `json:"htmlUrl"`
	Timeline     []TimelineItem `json:"timeline"`
}

func (c *Client) pull(ctx context.Context, repo string, number int) (*gh.PullRequest, error) {
	pr, _, err := c.gh.PullRequests.Get(withTTL(ctx, ttlPull), c.org, repo, number)
	return pr, mapError(err)
}

func (c *Client) Pull(ctx context.Context, repo string, number int) (Pull, error) {
	pr, err := c.pull(ctx, repo, number)
	if err != nil {
		return Pull{}, err
	}
	var (
		comments []*gh.IssueComment
		reviews  []*gh.PullRequestReview
		code     []*gh.PullRequestComment
	)
	g, gctx := errgroup.WithContext(withTTL(ctx, ttlPull))
	g.Go(func() (err error) {
		comments, err = all(gctx, func(ctx context.Context, o gh.ListOptions) ([]*gh.IssueComment, *gh.Response, error) {
			return c.gh.Issues.ListComments(ctx, c.org, repo, number, &gh.IssueListCommentsOptions{ListOptions: o})
		})
		return err
	})
	g.Go(func() (err error) {
		reviews, err = all(gctx, func(ctx context.Context, o gh.ListOptions) ([]*gh.PullRequestReview, *gh.Response, error) {
			return c.gh.PullRequests.ListReviews(ctx, c.org, repo, number, &o)
		})
		return err
	})
	g.Go(func() (err error) {
		code, err = all(gctx, func(ctx context.Context, o gh.ListOptions) ([]*gh.PullRequestComment, *gh.Response, error) {
			return c.gh.PullRequests.ListComments(ctx, c.org, repo, number, &gh.PullRequestListCommentsOptions{ListOptions: o})
		})
		return err
	})
	if err := g.Wait(); err != nil {
		return Pull{}, err
	}
	p := Pull{
		Number: pr.GetNumber(), Title: pr.GetTitle(), State: pr.GetState(), Draft: pr.GetDraft(),
		Author: user(pr.User), Body: pr.GetBody(), CreatedAt: timePtr(pr.CreatedAt),
		BaseRef: pr.GetBase().GetRef(), HeadRef: pr.GetHead().GetRef(), HeadSHA: pr.GetHead().GetSHA(),
		Labels: []Label{}, Commits: pr.GetCommits(), ChangedFiles: pr.GetChangedFiles(),
		Additions: pr.GetAdditions(), Deletions: pr.GetDeletions(), HTMLURL: pr.GetHTMLURL(),
		Timeline: timeline(comments, reviews, code),
	}
	if pr.MergedAt != nil {
		p.State = "merged"
	}
	for _, l := range pr.Labels {
		p.Labels = append(p.Labels, Label{l.GetName(), l.GetColor()})
	}
	return p, nil
}

func timeline(comments []*gh.IssueComment, reviews []*gh.PullRequestReview, code []*gh.PullRequestComment) []TimelineItem {
	items := []TimelineItem{}
	for _, c := range comments {
		items = append(items, TimelineItem{
			Type:    "comment",
			Comment: Comment{c.GetID(), user(c.User), c.GetBody(), timePtr(c.CreatedAt)},
			Threads: []Thread{},
		})
	}

	// Replies point to the first comment of their thread. The thread belongs
	// to the review that started it.
	slices.SortStableFunc(code, func(a, b *gh.PullRequestComment) int {
		return a.GetCreatedAt().Compare(b.GetCreatedAt().Time)
	})
	threads := map[int64]*Thread{}
	byReview := map[int64][]*Thread{}
	start := func(c *gh.PullRequestComment) {
		line := c.GetLine()
		if line == 0 { // outdated comment
			line = c.GetOriginalLine()
		}
		th := &Thread{Path: c.GetPath(), Line: line, DiffHunk: c.GetDiffHunk()}
		threads[c.GetID()] = th
		byReview[c.GetPullRequestReviewID()] = append(byReview[c.GetPullRequestReviewID()], th)
	}
	for _, c := range code {
		if c.GetInReplyTo() == 0 {
			start(c)
		}
	}
	for _, c := range code {
		root := c.GetInReplyTo()
		if root == 0 {
			root = c.GetID()
		}
		if threads[root] == nil { // the first comment was deleted
			start(c)
			threads[root] = threads[c.GetID()]
		}
		threads[root].Comments = append(threads[root].Comments,
			Comment{c.GetID(), user(c.User), c.GetBody(), timePtr(c.CreatedAt)})
	}

	for _, r := range reviews {
		outcome := map[string]string{
			"APPROVED": "approved", "CHANGES_REQUESTED": "changes_requested",
			"COMMENTED": "commented", "DISMISSED": "dismissed",
		}[r.GetState()]
		if outcome == "" { // pending reviews are private drafts of the token's owner
			continue
		}
		own := byReview[r.GetID()]
		if outcome == "commented" && r.GetBody() == "" && len(own) == 0 {
			continue // created by GitHub to hold a reply shown in its thread
		}
		item := TimelineItem{
			Type: "review", Outcome: outcome, Threads: []Thread{},
			Comment: Comment{r.GetID(), user(r.User), r.GetBody(), timePtr(r.SubmittedAt)},
		}
		for _, th := range own {
			item.Threads = append(item.Threads, *th)
		}
		items = append(items, item)
	}
	slices.SortStableFunc(items, func(a, b TimelineItem) int {
		if a.CreatedAt == nil || b.CreatedAt == nil {
			return 0
		}
		return a.CreatedAt.Compare(*b.CreatedAt)
	})
	return items
}

type PullCommits struct {
	Commits []Commit `json:"commits"`
	Total   int      `json:"total"`
}

func (c *Client) PullCommits(ctx context.Context, repo string, number int) (PullCommits, error) {
	pr, err := c.pull(ctx, repo, number)
	if err != nil {
		return PullCommits{}, err
	}
	list, err := all(withTTL(ctx, ttlPull), func(ctx context.Context, o gh.ListOptions) ([]*gh.RepositoryCommit, *gh.Response, error) {
		return c.gh.PullRequests.ListCommits(ctx, c.org, repo, number, &o)
	})
	if err != nil {
		return PullCommits{}, err
	}
	out := PullCommits{Commits: make([]Commit, 0, len(list)), Total: max(pr.GetCommits(), len(list))}
	for _, rc := range list {
		author := user(rc.Author)
		if rc.Author.GetLogin() == "" { // no GitHub account for the commit's email
			author = User{Login: rc.GetCommit().GetAuthor().GetName()}
		}
		out.Commits = append(out.Commits, Commit{
			SHA: rc.GetSHA(), Message: rc.GetCommit().GetMessage(),
			Author: author, Date: authorDate(rc.GetCommit().GetAuthor()),
		})
	}
	return out, nil
}

type PullFile struct {
	Path      string `json:"path"`
	OldPath   string `json:"oldPath"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Patch     string `json:"patch"`
}

type PullFiles struct {
	Files     []PullFile `json:"files"`
	Total     int        `json:"total"`
	Additions int        `json:"additions"`
	Deletions int        `json:"deletions"`
}

func (c *Client) PullFiles(ctx context.Context, repo string, number int) (PullFiles, error) {
	pr, err := c.pull(ctx, repo, number)
	if err != nil {
		return PullFiles{}, err
	}
	list, err := all(withTTL(ctx, ttlPull), func(ctx context.Context, o gh.ListOptions) ([]*gh.CommitFile, *gh.Response, error) {
		return c.gh.PullRequests.ListFiles(ctx, c.org, repo, number, &o)
	})
	if err != nil {
		return PullFiles{}, err
	}
	out := PullFiles{
		Files: make([]PullFile, 0, len(list)), Total: max(pr.GetChangedFiles(), len(list)),
		Additions: pr.GetAdditions(), Deletions: pr.GetDeletions(),
	}
	for _, f := range list {
		out.Files = append(out.Files, PullFile{
			f.GetFilename(), f.GetPreviousFilename(), f.GetStatus(),
			f.GetAdditions(), f.GetDeletions(), f.GetPatch(),
		})
	}
	return out, nil
}

type Status struct {
	Name        string `json:"name"`
	State       string `json:"state"` // success, failure, error, or pending
	Description string `json:"description"`
	URL         string `json:"url"`
}

type Checks struct {
	Runs     []Run    `json:"runs"`
	Statuses []Status `json:"statuses"`
}

func (c *Client) PullChecks(ctx context.Context, repo string, number int) (Checks, error) {
	pr, err := c.pull(ctx, repo, number)
	if err != nil {
		return Checks{}, err
	}
	sha := pr.GetHead().GetSHA()
	checks := Checks{Runs: []Run{}, Statuses: []Status{}}
	g, gctx := errgroup.WithContext(withTTL(ctx, ttlRuns))
	g.Go(func() error {
		runs, err := all(gctx, func(ctx context.Context, o gh.ListOptions) ([]*gh.WorkflowRun, *gh.Response, error) {
			list, resp, err := c.gh.Actions.ListRepositoryWorkflowRuns(ctx, c.org, repo,
				&gh.ListWorkflowRunsOptions{HeadSHA: sha, ExcludePullRequests: true, ListOptions: o})
			if err != nil {
				return nil, resp, err
			}
			return list.WorkflowRuns, resp, nil
		})
		for _, r := range runs {
			checks.Runs = append(checks.Runs, run(r))
		}
		return err
	})
	g.Go(func() error {
		statuses, err := all(gctx, func(ctx context.Context, o gh.ListOptions) ([]*gh.RepoStatus, *gh.Response, error) {
			combined, resp, err := c.gh.Repositories.GetCombinedStatus(ctx, c.org, repo, sha, &o)
			if err != nil {
				return nil, resp, err
			}
			return combined.Statuses, resp, nil
		})
		for _, s := range statuses {
			checks.Statuses = append(checks.Statuses, Status{s.GetContext(), s.GetState(), s.GetDescription(), s.GetTargetURL()})
		}
		return err
	})
	return checks, g.Wait()
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
