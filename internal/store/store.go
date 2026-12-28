// Package store keeps the repository catalog in SQLite.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"time"

	_ "modernc.org/sqlite" // database driver
)

type Repo struct {
	ID            int64      `json:"id"`
	Name          string     `json:"name"`
	Description   string     `json:"description"`
	Visibility    string     `json:"visibility"`
	DefaultBranch string     `json:"defaultBranch"`
	Language      string     `json:"language"`
	Archived      bool       `json:"archived"`
	PushedAt      *time.Time `json:"pushedAt"`
	HTMLURL       string     `json:"htmlUrl"`
}

func (r Repo) equal(o Repo) bool {
	samePush := (r.PushedAt == nil) == (o.PushedAt == nil) &&
		(r.PushedAt == nil || r.PushedAt.Equal(*o.PushedAt))
	r.PushedAt, o.PushedAt = nil, nil
	return samePush && r == o
}

type Counts struct{ Added, Updated, Removed int }

// ErrNotFound means the repository is not in the catalog.
var ErrNotFound = errors.New("repository not in catalog")

// Store serves the catalog of one organization. A catalog written for a
// different organization is treated as absent.
type Store struct {
	db  *sql.DB
	org string
}

const schema = `
CREATE TABLE IF NOT EXISTS repositories (
	id             INTEGER PRIMARY KEY,
	name           TEXT NOT NULL UNIQUE COLLATE NOCASE,
	description    TEXT NOT NULL,
	visibility     TEXT NOT NULL,
	default_branch TEXT NOT NULL,
	language       TEXT NOT NULL,
	archived       INTEGER NOT NULL,
	pushed_at      INTEGER,
	html_url       TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS sync_state (
	id        INTEGER PRIMARY KEY CHECK (id = 1),
	org       TEXT NOT NULL COLLATE NOCASE,
	synced_at INTEGER NOT NULL
);`

func Open(path, org string) (*Store, error) {
	dsn := "file:" + (&url.URL{Path: path}).EscapedPath() +
		"?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	return &Store{db: db, org: org}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// LastSync returns the time of the last completed sync, or nil.
func (s *Store) LastSync(ctx context.Context) (*time.Time, error) {
	var unix int64
	err := s.db.QueryRowContext(ctx, `SELECT synced_at FROM sync_state WHERE org = ?`, s.org).Scan(&unix)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t := time.Unix(unix, 0).UTC()
	return &t, nil
}

const selectRepos = `SELECT r.id, r.name, r.description, r.visibility, r.default_branch,
	r.language, r.archived, r.pushed_at, r.html_url FROM repositories r`

func scan(row interface{ Scan(...any) error }) (Repo, error) {
	var r Repo
	var pushed sql.NullInt64
	err := row.Scan(&r.ID, &r.Name, &r.Description, &r.Visibility, &r.DefaultBranch,
		&r.Language, &r.Archived, &pushed, &r.HTMLURL)
	if pushed.Valid {
		t := time.Unix(pushed.Int64, 0).UTC()
		r.PushedAt = &t
	}
	return r, err
}

type querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func query(ctx context.Context, q querier, text string, args ...any) ([]Repo, error) {
	rows, err := q.QueryContext(ctx, text, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	repos := []Repo{}
	for rows.Next() {
		r, err := scan(rows)
		if err != nil {
			return nil, err
		}
		repos = append(repos, r)
	}
	return repos, rows.Err()
}

// List returns all repositories, most recently pushed first.
func (s *Store) List(ctx context.Context) ([]Repo, error) {
	return query(ctx, s.db, selectRepos+` JOIN sync_state s ON s.org = ?
		ORDER BY r.pushed_at IS NULL, r.pushed_at DESC, r.name`, s.org)
}

// Get finds a repository by name, ignoring case.
func (s *Store) Get(ctx context.Context, name string) (Repo, error) {
	r, err := scan(s.db.QueryRowContext(ctx,
		selectRepos+` JOIN sync_state s ON s.org = ? WHERE r.name = ?`, s.org, name))
	if errors.Is(err, sql.ErrNoRows) {
		return Repo{}, ErrNotFound
	}
	return r, err
}

// Replace swaps the whole catalog in one transaction.
func (s *Store) Replace(ctx context.Context, repos []Repo, now time.Time) (Counts, error) {
	var counts Counts
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return counts, err
	}
	defer tx.Rollback()

	old, err := query(ctx, tx, selectRepos)
	if err != nil {
		return counts, err
	}
	byID := make(map[int64]Repo, len(old))
	for _, r := range old {
		byID[r.ID] = r
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM repositories`); err != nil {
		return counts, err
	}
	for _, r := range repos {
		var pushed any
		if r.PushedAt != nil {
			t := r.PushedAt.UTC().Truncate(time.Second)
			r.PushedAt = &t
			pushed = t.Unix()
		}
		if prev, ok := byID[r.ID]; !ok {
			counts.Added++
		} else {
			if !prev.equal(r) {
				counts.Updated++
			}
			delete(byID, r.ID)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO repositories VALUES (?,?,?,?,?,?,?,?,?)`,
			r.ID, r.Name, r.Description, r.Visibility, r.DefaultBranch,
			r.Language, r.Archived, pushed, r.HTMLURL); err != nil {
			return counts, fmt.Errorf("store %s: %w", r.Name, err)
		}
	}
	counts.Removed = len(byID)
	if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO sync_state VALUES (1, ?, ?)`,
		s.org, now.Unix()); err != nil {
		return counts, err
	}
	return counts, tx.Commit()
}
