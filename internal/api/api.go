// Package api serves the read-only JSON API and the frontend.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"octoview/internal/github"
	"octoview/internal/resolve"
	"octoview/internal/store"
)

type Server struct {
	Org    string
	GitHub *github.Client
	Store  *store.Store
	Static fs.FS
	Log    *slog.Logger
}

const appPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' https: data:; font-src 'self' data:; connect-src 'self'; object-src 'none'; " +
	"base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

const rawPolicy = "default-src 'none'; style-src 'unsafe-inline'; sandbox"

type repoHandler func(r *http.Request, repo store.Repo) (any, error)

func (s *Server) Handler() http.Handler {
	api := http.NewServeMux()
	handle := func(path string, h func(r *http.Request) (any, error)) {
		api.HandleFunc("/_api/"+path, func(w http.ResponseWriter, r *http.Request) {
			v, err := h(r)
			s.respond(w, r, v, err)
		})
	}
	// Every repository route goes through the catalog check.
	repo := func(path string, h repoHandler) {
		handle("repos/{repo}"+path, func(r *http.Request) (any, error) {
			entry, err := s.repo(r)
			if err != nil {
				return nil, err
			}
			return h(r, entry)
		})
	}
	gh := s.GitHub

	handle("meta", s.meta)
	handle("repos", func(r *http.Request) (any, error) { return s.Store.List(r.Context()) })
	handle("resolve", s.resolve)
	repo("", func(_ *http.Request, e store.Repo) (any, error) { return e, nil })
	repo("/refs", func(r *http.Request, e store.Repo) (any, error) { return gh.Refs(r.Context(), e.Name) })
	repo("/tree", func(r *http.Request, e store.Repo) (any, error) {
		return gh.Directory(r.Context(), e.Name, e.DefaultBranch, r.URL.Query().Get("refpath"))
	})
	repo("/blob", func(r *http.Request, e store.Repo) (any, error) {
		return gh.File(r.Context(), e.Name, e.DefaultBranch, r.URL.Query().Get("refpath"))
	})
	api.HandleFunc("/_api/repos/{repo}/raw", s.raw)
	repo("/pulls", func(r *http.Request, e store.Repo) (any, error) {
		q := r.URL.Query()
		state := q.Get("state")
		if state == "" {
			state = "open"
		}
		return gh.Pulls(r.Context(), e.Name, state, q.Get("after"), q.Get("before"))
	})
	numbered := func(path string, h func(ctx context.Context, repo string, n int64) (any, error)) {
		repo(path, func(r *http.Request, e store.Repo) (any, error) {
			n, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
			if err != nil || n < 1 {
				return nil, &github.Error{Code: github.CodeNotFound, Message: "Not found."}
			}
			return h(r.Context(), e.Name, n)
		})
	}
	numbered("/pulls/{id}", func(ctx context.Context, repo string, n int64) (any, error) { return gh.Pull(ctx, repo, int(n)) })
	numbered("/pulls/{id}/commits", func(ctx context.Context, repo string, n int64) (any, error) {
		return gh.PullCommits(ctx, repo, int(n))
	})
	numbered("/pulls/{id}/checks", func(ctx context.Context, repo string, n int64) (any, error) {
		return gh.PullChecks(ctx, repo, int(n))
	})
	numbered("/pulls/{id}/files", func(ctx context.Context, repo string, n int64) (any, error) {
		return gh.PullFiles(ctx, repo, int(n))
	})
	repo("/workflows", func(r *http.Request, e store.Repo) (any, error) { return gh.Workflows(r.Context(), e.Name) })
	repo("/runs", func(r *http.Request, e store.Repo) (any, error) {
		q := r.URL.Query()
		page, _ := strconv.Atoi(q.Get("page"))
		return gh.Runs(r.Context(), e.Name, github.RunFilter{
			Workflow: q.Get("workflow"), Branch: q.Get("branch"), Status: q.Get("status"), Page: max(page, 1),
		})
	})
	numbered("/runs/{id}", func(ctx context.Context, repo string, n int64) (any, error) { return gh.Run(ctx, repo, n) })
	numbered("/jobs/{id}", func(ctx context.Context, repo string, n int64) (any, error) { return gh.Job(ctx, repo, n) })
	numbered("/jobs/{id}/logs", func(ctx context.Context, repo string, n int64) (any, error) { return gh.Logs(ctx, repo, n) })
	handle("", func(*http.Request) (any, error) {
		return nil, &github.Error{Code: github.CodeNotFound, Message: "No such endpoint."}
	})

	root := http.NewServeMux()
	root.Handle("/_api/", api)
	root.Handle("/_assets/", s.assets())
	root.HandleFunc("/", s.index)
	return s.middleware(root)
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", appPolicy)
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.Set("Allow", "GET, HEAD")
			writeError(w, http.StatusMethodNotAllowed, errorBody{Code: "method_not_allowed", Message: "Octoview is read-only."})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) repo(r *http.Request) (store.Repo, error) {
	name := r.PathValue("repo")
	entry, err := s.Store.Get(r.Context(), name)
	if errors.Is(err, store.ErrNotFound) {
		return entry, &resolve.Error{
			Code:    resolve.CodeUnknownRepo,
			Message: "The repository " + name + " is not in the catalog. If it is new, run \"octoview sync\" on the server.",
		}
	}
	return entry, err
}

func (s *Server) meta(r *http.Request) (any, error) {
	last, err := s.Store.LastSync(r.Context())
	return map[string]any{"org": s.Org, "lastSync": last}, err
}

func (s *Server) resolve(r *http.Request) (any, error) {
	var failure error
	path, err := resolve.Resolve(r.URL.Query().Get("url"), s.Org, func(name string) (string, bool) {
		entry, err := s.Store.Get(r.Context(), name)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			failure = err
		}
		return entry.Name, err == nil
	})
	if failure != nil {
		return nil, failure
	}
	return map[string]string{"path": path}, err
}

// raw serves images. The policy keeps scripts in SVG files from running.
func (s *Server) raw(w http.ResponseWriter, r *http.Request) {
	entry, err := s.repo(r)
	if err != nil {
		s.respond(w, r, nil, err)
		return
	}
	data, media, err := s.GitHub.Image(r.Context(), entry.Name, entry.DefaultBranch, r.URL.Query().Get("refpath"))
	if err != nil {
		s.respond(w, r, nil, err)
		return
	}
	w.Header().Set("Content-Type", media)
	w.Header().Set("Content-Security-Policy", rawPolicy)
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.Write(data)
}

type errorBody struct {
	Code      string     `json:"code"`
	Message   string     `json:"message"`
	ResetAt   *time.Time `json:"resetAt,omitempty"`
	Ref       string     `json:"ref,omitempty"`
	RepoPath  string     `json:"repoPath,omitempty"`
	GitHubURL string     `json:"githubUrl,omitempty"`
}

var statusByCode = map[string]int{
	github.CodeTokenInvalid:     http.StatusBadGateway,
	github.CodePermissionDenied: http.StatusForbidden,
	github.CodeNotFound:         http.StatusNotFound,
	github.CodeRateLimited:      http.StatusTooManyRequests,
	github.CodeUnavailable:      http.StatusBadGateway,
	github.CodeEmptyRepository:  http.StatusConflict,
	github.CodeIsFile:           http.StatusConflict,
	github.CodeIsDirectory:      http.StatusConflict,
	github.CodeLogExpired:       http.StatusGone,
	github.CodeLogNotReady:      http.StatusConflict,
	github.CodeUnsupportedMedia: http.StatusUnsupportedMediaType,
	resolve.CodeUnknownRepo:     http.StatusNotFound,
}

func (s *Server) respond(w http.ResponseWriter, r *http.Request, v any, err error) {
	w.Header().Set("Cache-Control", "no-store")
	if err == nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
		return
	}
	if errors.Is(err, context.Canceled) {
		return // the browser left
	}
	var ghErr *github.Error
	var urlErr *resolve.Error
	switch {
	case errors.As(err, &ghErr):
		status := statusByCode[ghErr.Code]
		if status >= 500 || status == http.StatusForbidden || status == http.StatusTooManyRequests {
			s.Log.Warn("github request failed", "path", r.URL.Path, "error", err)
		}
		writeError(w, status, errorBody{Code: ghErr.Code, Message: ghErr.Message, ResetAt: ghErr.ResetAt, Ref: ghErr.Ref})
	case errors.As(err, &urlErr):
		status := statusByCode[urlErr.Code]
		if status == 0 {
			status = http.StatusUnprocessableEntity
		}
		writeError(w, status, errorBody{Code: urlErr.Code, Message: urlErr.Message, RepoPath: urlErr.RepoPath, GitHubURL: urlErr.GitHubURL})
	default:
		s.Log.Error("request failed", "path", r.URL.Path, "error", err)
		writeError(w, http.StatusInternalServerError, errorBody{Code: "internal", Message: "Octoview failed to handle this request."})
	}
}

func writeError(w http.ResponseWriter, status int, body errorBody) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]errorBody{"error": body})
}

func (s *Server) assets() http.Handler {
	files := http.FileServerFS(s.Static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") { // no directory listings
			http.NotFound(w, r)
			return
		}
		if _, err := fs.Stat(s.Static, strings.TrimPrefix(r.URL.Path, "/")); err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable") // names contain a hash
		files.ServeHTTP(w, r)
	})
}

func (s *Server) index(w http.ResponseWriter, _ *http.Request) {
	page, err := fs.ReadFile(s.Static, "index.html")
	if err != nil {
		http.Error(w, "The frontend is not built. Run: make web", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(page)
}
