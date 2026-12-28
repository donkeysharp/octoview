// Package github reads one organization's data from the GitHub API.
package github

import (
	"context"
	"net/http"
	"strings"
	"time"

	gh "github.com/google/go-github/v88/github"
	"golang.org/x/sync/errgroup"

	"octoview/internal/cache"
	"octoview/internal/store"
)

const (
	ttlRefs = 60 * time.Second
	ttlPull = 30 * time.Second
	ttlRuns = 5 * time.Second
	ttlLogs = 10 * time.Minute

	cacheBytes = 256 << 20
	perPage    = 100
)

type Options struct {
	Token  string
	Org    string
	APIURL string
	// Now replaces the clock, for tests.
	Now func() time.Time
}

type Client struct {
	gh    *gh.Client
	org   string
	cache *cache.Cache
	gate  *gate
	// api sends authenticated requests without following redirects.
	api *http.Client
	// plain never carries the token. It downloads job logs.
	plain *http.Client
}

func New(o Options) (*Client, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	base := strings.TrimSuffix(o.APIURL, "/") + "/"
	host, err := hostOf(base)
	if err != nil {
		return nil, err
	}
	c := cache.New(cacheBytes)
	c.SetClock(o.Now)
	g := &gate{now: o.Now}
	tr := &transport{base: http.DefaultTransport, host: host, token: o.Token, cache: c, gate: g}
	client, err := gh.NewClient(
		gh.WithHTTPClient(&http.Client{Transport: tr, Timeout: 60 * time.Second}),
		gh.WithURLs(&base, nil),
		gh.WithUserAgent("octoview"),
		gh.WithDisableRateLimitCheck(),
	)
	if err != nil {
		return nil, err
	}
	return &Client{
		gh:    client,
		org:   o.Org,
		cache: c,
		gate:  g,
		api: &http.Client{
			Transport:     tr,
			Timeout:       60 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		plain: &http.Client{Timeout: 2 * time.Minute},
	}, nil
}

// all reads every page. Pages after the first are read in parallel when
// GitHub reports how many there are.
func all[T any](ctx context.Context, fetch func(context.Context, gh.ListOptions) ([]T, *gh.Response, error)) ([]T, error) {
	items, resp, err := fetch(ctx, gh.ListOptions{Page: 1, PerPage: perPage})
	if err != nil {
		return nil, mapError(err)
	}
	if resp.LastPage > 1 {
		pages := make([][]T, resp.LastPage+1)
		g, ctx := errgroup.WithContext(ctx)
		g.SetLimit(6)
		for p := 2; p <= resp.LastPage; p++ {
			g.Go(func() error {
				var err error
				pages[p], _, err = fetch(ctx, gh.ListOptions{Page: p, PerPage: perPage})
				return err
			})
		}
		if err := g.Wait(); err != nil {
			return nil, mapError(err)
		}
		for _, page := range pages {
			items = append(items, page...)
		}
		return items, nil
	}
	for next := resp.NextPage; next != 0; {
		more, resp, err := fetch(ctx, gh.ListOptions{Page: next, PerPage: perPage})
		if err != nil {
			return nil, mapError(err)
		}
		items = append(items, more...)
		next = resp.NextPage
	}
	return items, nil
}

// ListRepos returns every repository of the organization the token can see.
func (c *Client) ListRepos(ctx context.Context) ([]store.Repo, error) {
	list, err := all(ctx, func(ctx context.Context, o gh.ListOptions) ([]*gh.Repository, *gh.Response, error) {
		return c.gh.Repositories.ListByOrg(ctx, c.org, &gh.RepositoryListByOrgOptions{Type: "all", Sort: "full_name", ListOptions: o})
	})
	if err != nil {
		return nil, err
	}
	repos := make([]store.Repo, 0, len(list))
	seen := map[int64]bool{}
	for _, r := range list {
		if seen[r.GetID()] { // a repository can move between pages while reading
			continue
		}
		seen[r.GetID()] = true
		visibility := r.GetVisibility()
		if visibility == "" {
			visibility = "public"
			if r.GetPrivate() {
				visibility = "private"
			}
		}
		repos = append(repos, store.Repo{
			ID:            r.GetID(),
			Name:          r.GetName(),
			Description:   r.GetDescription(),
			Visibility:    visibility,
			DefaultBranch: r.GetDefaultBranch(),
			Language:      r.GetLanguage(),
			Archived:      r.GetArchived(),
			PushedAt:      timePtr(r.PushedAt),
			HTMLURL:       r.GetHTMLURL(),
		})
	}
	return repos, nil
}

func timePtr(t *gh.Timestamp) *time.Time {
	if t == nil || t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

// authorDate accepts a commit without author data.
func authorDate(a *gh.CommitAuthor) *time.Time {
	if a == nil {
		return nil
	}
	return timePtr(a.Date)
}

// User is the author of something.
type User struct {
	Login     string `json:"login"`
	AvatarURL string `json:"avatarUrl"`
}

func user(u *gh.User) User {
	if u.GetLogin() == "" {
		return User{Login: "ghost"} // deleted account
	}
	return User{u.GetLogin(), u.GetAvatarURL()}
}
