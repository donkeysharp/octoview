package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

var ctx = context.Background()

func at(unix int64) *time.Time { t := time.Unix(unix, 0).UTC(); return &t }

func open(t *testing.T, path, org string) *Store {
	t.Helper()
	s, err := Open(path, org)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestCatalogRoundTrip(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "with space?.db"), "acme")
	if last, err := s.LastSync(ctx); err != nil || last != nil {
		t.Fatalf("new database: %v %v", last, err)
	}
	api := Repo{ID: 1, Name: "Api", Description: "d", Visibility: "private", DefaultBranch: "main", Language: "Go", PushedAt: at(100), HTMLURL: "u"}
	web := Repo{ID: 2, Name: "web", Visibility: "public", Archived: true, PushedAt: at(200)}
	never := Repo{ID: 3, Name: "never", Visibility: "internal"}
	counts, err := s.Replace(ctx, []Repo{never, api, web}, time.Unix(500, 0))
	if err != nil || counts != (Counts{Added: 3}) {
		t.Fatalf("%+v %v", counts, err)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 3 {
		t.Fatalf("%v %v", list, err)
	}
	if list[0].Name != "web" || list[1].Name != "Api" || list[2].Name != "never" {
		t.Fatalf("wrong order: %v", list)
	}
	got, err := s.Get(ctx, "aPI")
	if err != nil || !got.equal(api) {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := s.Get(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if last, _ := s.LastSync(ctx); last == nil || last.Unix() != 500 {
		t.Fatalf("last sync %v", last)
	}
}

func TestReplaceCounts(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "a.db"), "acme")
	s.Replace(ctx, []Repo{{ID: 1, Name: "one"}, {ID: 2, Name: "two"}, {ID: 3, Name: "three"}}, time.Now())
	// 1 unchanged, 2 renamed, 3 gone, 4 new.
	counts, err := s.Replace(ctx, []Repo{{ID: 1, Name: "one"}, {ID: 2, Name: "deux"}, {ID: 4, Name: "four"}}, time.Now())
	if err != nil || counts != (Counts{1, 1, 1}) {
		t.Fatalf("%+v %v", counts, err)
	}
	if _, err := s.Get(ctx, "two"); !errors.Is(err, ErrNotFound) {
		t.Fatal("old name still listed")
	}
}

func TestOtherOrganizationCountsAsNeverSynced(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.db")
	open(t, path, "acme").Replace(ctx, []Repo{{ID: 1, Name: "one"}}, time.Now())
	other := open(t, path, "globex")
	if last, _ := other.LastSync(ctx); last != nil {
		t.Fatal("sync state leaked across organizations")
	}
	if list, _ := other.List(ctx); len(list) != 0 {
		t.Fatal("catalog leaked across organizations")
	}
	if _, err := other.Get(ctx, "one"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}
