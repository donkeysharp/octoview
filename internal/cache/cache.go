// Package cache is a size-bounded in-memory cache with expiry. Simultaneous
// requests for one key share a single fetch.
package cache

import (
	"container/list"
	"context"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// Forever is the TTL for content that cannot change.
const Forever time.Duration = -1

type Entry struct {
	Value any
	Size  int64
	// ETag allows cheap revalidation of an expired entry.
	ETag string
	// NoStore returns the value to waiting callers without keeping it.
	NoStore bool
}

// Fetch loads a value. prev is the expired entry, or nil. Returning *prev
// renews it.
type Fetch func(ctx context.Context, prev *Entry) (Entry, error)

type item struct {
	key     string
	entry   Entry
	expires time.Time // zero means never
}

type Cache struct {
	max     int64
	timeout time.Duration
	now     func() time.Time
	group   singleflight.Group

	mu    sync.Mutex
	size  int64
	order *list.List // most recently used first
	items map[string]*list.Element
}

func New(maxBytes int64) *Cache {
	return &Cache{
		max:     maxBytes,
		timeout: 60 * time.Second,
		now:     time.Now,
		order:   list.New(),
		items:   map[string]*list.Element{},
	}
}

// SetClock replaces the clock, for tests.
func (c *Cache) SetClock(now func() time.Time) { c.now = now }

// Do returns the cached entry for key, or calls fetch.
func (c *Cache) Do(ctx context.Context, key string, ttl time.Duration, fetch Fetch) (Entry, error) {
	if entry, fresh := c.get(key); fresh {
		return *entry, nil
	}
	ch := c.group.DoChan(key, func() (any, error) {
		prev, fresh := c.get(key)
		if fresh {
			return *prev, nil
		}
		// Detached, so one caller leaving does not fail the others.
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.timeout)
		defer cancel()
		// Taken before the fetch, so age is never understated.
		start := c.now()
		entry, err := fetch(fetchCtx, prev)
		if err != nil {
			return Entry{}, err
		}
		if !entry.NoStore {
			c.put(key, entry, start, ttl)
		}
		return entry, nil
	})
	select {
	case <-ctx.Done():
		return Entry{}, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return Entry{}, res.Err
		}
		return res.Val.(Entry), nil
	}
}

func (c *Cache) get(key string) (*Entry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return nil, false
	}
	c.order.MoveToFront(el)
	it := el.Value.(*item)
	entry := it.entry
	return &entry, it.expires.IsZero() || c.now().Before(it.expires)
}

func (c *Cache) put(key string, entry Entry, start time.Time, ttl time.Duration) {
	var expires time.Time
	if ttl != Forever {
		expires = start.Add(ttl)
	}
	size := entry.Size + int64(len(key))
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		c.remove(el)
	}
	if size > c.max {
		return
	}
	c.items[key] = c.order.PushFront(&item{key, entry, expires})
	c.size += size
	for c.size > c.max {
		c.remove(c.order.Back())
	}
}

func (c *Cache) remove(el *list.Element) {
	it := el.Value.(*item)
	c.order.Remove(el)
	delete(c.items, it.key)
	c.size -= it.entry.Size + int64(len(it.key))
}
