package cache

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func value(v string, calls *int) Fetch {
	return func(context.Context, *Entry) (Entry, error) {
		*calls++
		return Entry{Value: v, Size: int64(len(v))}, nil
	}
}

func TestExpiry(t *testing.T) {
	ck := &clock{time.Unix(1000, 0)}
	c := New(1000)
	c.SetClock(ck.now)
	calls := 0
	ctx := context.Background()
	c.Do(ctx, "k", 30*time.Second, value("v", &calls))
	ck.t = ck.t.Add(29 * time.Second)
	c.Do(ctx, "k", 30*time.Second, value("v", &calls))
	if calls != 1 {
		t.Fatalf("fresh entry fetched again: %d calls", calls)
	}
	ck.t = ck.t.Add(2 * time.Second)
	c.Do(ctx, "k", 30*time.Second, value("v", &calls))
	if calls != 2 {
		t.Fatalf("expired entry not fetched: %d calls", calls)
	}
	c.Do(ctx, "f", Forever, value("v", &calls))
	ck.t = ck.t.Add(1000 * time.Hour)
	c.Do(ctx, "f", Forever, value("v", &calls))
	if calls != 3 {
		t.Fatalf("permanent entry fetched again: %d calls", calls)
	}
}

func TestExpiredEntryIsOfferedForRevalidation(t *testing.T) {
	ck := &clock{time.Unix(1000, 0)}
	c := New(1000)
	c.SetClock(ck.now)
	ctx := context.Background()
	c.Do(ctx, "k", time.Second, func(context.Context, *Entry) (Entry, error) {
		return Entry{Value: "v", ETag: "e1"}, nil
	})
	ck.t = ck.t.Add(time.Minute)
	got, err := c.Do(ctx, "k", time.Second, func(_ context.Context, prev *Entry) (Entry, error) {
		if prev == nil || prev.ETag != "e1" {
			t.Fatalf("previous entry missing: %+v", prev)
		}
		return *prev, nil
	})
	if err != nil || got.Value != "v" {
		t.Fatalf("got %v %v", got, err)
	}
}

func TestEvictionDropsLeastRecentlyUsed(t *testing.T) {
	c := New(30)
	ctx := context.Background()
	calls := 0
	big := strings.Repeat("x", 9) // 10 bytes with the key
	for _, k := range []string{"a", "b", "c"} {
		c.Do(ctx, k, Forever, value(big, &calls))
	}
	c.Do(ctx, "a", Forever, value(big, &calls)) // touch a
	c.Do(ctx, "d", Forever, value(big, &calls)) // evicts b
	calls = 0
	c.Do(ctx, "a", Forever, value(big, &calls))
	c.Do(ctx, "c", Forever, value(big, &calls))
	if calls != 0 {
		t.Fatal("recently used entries were evicted")
	}
	c.Do(ctx, "b", Forever, value(big, &calls))
	if calls != 1 {
		t.Fatal("least recently used entry was kept")
	}
	c.Do(ctx, "huge", Forever, value(strings.Repeat("x", 100), &calls))
	if c.size > c.max {
		t.Fatalf("size %d exceeds %d", c.size, c.max)
	}
}

func TestErrorsAreNotCached(t *testing.T) {
	c := New(100)
	boom := errors.New("boom")
	if _, err := c.Do(context.Background(), "k", Forever, func(context.Context, *Entry) (Entry, error) {
		return Entry{}, boom
	}); !errors.Is(err, boom) {
		t.Fatal(err)
	}
	calls := 0
	c.Do(context.Background(), "k", Forever, value("v", &calls))
	if calls != 1 {
		t.Fatal("error was cached")
	}
}

func TestConcurrentRequestsShareOneFetch(t *testing.T) {
	c := New(1000)
	var calls atomic.Int32
	release := make(chan struct{})
	fetch := func(ctx context.Context, _ *Entry) (Entry, error) {
		calls.Add(1)
		<-release
		return Entry{Value: "v"}, ctx.Err()
	}
	// The first caller gives up; the others must still get the value.
	first, cancel := context.WithCancel(context.Background())
	firstDone := make(chan struct{})
	go func() {
		defer close(firstDone)
		if _, err := c.Do(first, "k", Forever, fetch); !errors.Is(err, context.Canceled) {
			t.Errorf("first caller: %v", err)
		}
	}()
	for calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if e, err := c.Do(context.Background(), "k", Forever, fetch); err != nil || e.Value != "v" {
				t.Errorf("got %v %v", e, err)
			}
		})
	}
	cancel()
	<-firstDone
	close(release)
	wg.Wait()
	if n := calls.Load(); n != 1 {
		t.Fatalf("%d fetches", n)
	}
}
