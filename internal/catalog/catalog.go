// Package catalog copies the organization's repository list into the store.
package catalog

import (
	"context"
	"errors"
	"fmt"
	"time"

	"octoview/internal/github"
	"octoview/internal/store"
)

// Source lists the repositories the token can see.
type Source interface {
	ListRepos(ctx context.Context) ([]store.Repo, error)
}

// Sync replaces the stored catalog. The old one is kept on any failure.
func Sync(ctx context.Context, src Source, s *store.Store) (store.Counts, error) {
	repos, err := src.ListRepos(ctx)
	if err != nil {
		var e *github.Error
		if errors.As(err, &e) {
			if e.Code == github.CodeNotFound {
				return store.Counts{}, errors.New("organization not found, or the token cannot see it")
			}
			if e.ResetAt != nil {
				return store.Counts{}, fmt.Errorf("%s Try again after %s", e.Message, e.ResetAt.Format(time.RFC3339))
			}
			return store.Counts{}, errors.New(e.Message)
		}
		return store.Counts{}, err
	}
	return s.Replace(ctx, repos, time.Now())
}

// EnsureSynced syncs only if no sync has completed for the organization. It
// reports whether it did.
func EnsureSynced(ctx context.Context, src Source, s *store.Store) (bool, store.Counts, error) {
	last, err := s.LastSync(ctx)
	if err != nil || last != nil {
		return false, store.Counts{}, err
	}
	counts, err := Sync(ctx, src, s)
	return err == nil, counts, err
}
