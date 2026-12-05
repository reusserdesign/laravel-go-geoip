package geoip

import (
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"go.laravel.com/cache"
)

// ErrNoCacheTags is returned by [Cache.Flush] when there are no cache tags,
// since flushing would then clear the whole cache store, not only locations.
var ErrNoCacheTags = errors.New("geoip: the cache has no tags, so its locations can't be cleared alone")

// tagLifetime is how long a tag's namespace lasts, standing in for
// Laravel's forever.
const tagLifetime = 5 * 365 * 24 * time.Hour

// Cache keeps located addresses in an application cache store, under the
// configured tags, as torann/geoip's Cache does.
//
// Laravel for Go's cache has no tags, so Cache gives them the meaning
// Laravel's tagged cache does on every store: each tag has a namespace kept
// in the store under tag:<name>:key, a location is cached under a hash of
// its tags' namespaces, and flushing gives the tags new namespaces, which
// orphans every location cached under the old ones until they expire. That
// works on every store, so geoip:clear isn't limited to stores with tags as
// in PHP.
type Cache struct {
	store   string
	tags    []string
	expires time.Duration
}

// cache returns the store's cache in ctx's application.
func (c *Cache) cache(ctx context.Context) *cache.Cache {
	if c.store == "" {
		return cache.From(ctx)
	}

	return cache.Use(c.store)
}

// Tags returns the cache's tags.
func (c *Cache) Tags() []string {
	return c.tags
}

// key returns the store key for name: name itself without tags, or under a
// hash of the tags' namespaces, creating namespaces that don't exist yet.
func (c *Cache) key(ctx context.Context, name string) (string, error) {
	if len(c.tags) == 0 {
		return name, nil
	}
	store := c.cache(ctx)
	ids := make([]string, len(c.tags))
	for i, tag := range c.tags {
		key := tagKey(tag)
		id, ok, err := store.Get[string](ctx, key)
		if err != nil {
			return "", err
		}
		if !ok {
			// Add, then read back, so concurrent first uses agree.
			if _, err := store.Add(ctx, key, newNamespace(), tagLifetime); err != nil {
				return "", err
			}
			if id, _, err = store.Get[string](ctx, key); err != nil {
				return "", err
			}
		}
		ids[i] = id
	}
	sum := sha1.Sum([]byte(strings.Join(ids, "|")))

	return hex.EncodeToString(sum[:]) + ":" + name, nil
}

// Get returns the location cached for ip, and whether there was one.
func (c *Cache) Get(ctx context.Context, ip string) (*Location, bool, error) {
	key, err := c.key(ctx, ip)
	if err != nil {
		return nil, false, err
	}
	location, ok, err := c.cache(ctx).Get[Location](ctx, key)
	if err != nil || !ok {
		return nil, false, err
	}

	return &location, true, nil
}

// Set caches location for ip.
func (c *Cache) Set(ctx context.Context, ip string, location *Location) error {
	key, err := c.key(ctx, ip)
	if err != nil {
		return err
	}

	return c.cache(ctx).Put(ctx, key, location, c.expires)
}

// Flush clears every cached location, by giving the tags new namespaces. It
// returns [ErrNoCacheTags] when there are no tags.
func (c *Cache) Flush(ctx context.Context) error {
	if len(c.tags) == 0 {
		return ErrNoCacheTags
	}
	store := c.cache(ctx)
	for _, tag := range c.tags {
		if err := store.Put(ctx, tagKey(tag), newNamespace(), tagLifetime); err != nil {
			return err
		}
	}

	return nil
}

// tagKey is where tag's namespace is kept, as in Laravel's TagSet.
func tagKey(tag string) string {
	return "tag:" + tag + ":key"
}

// newNamespace returns a random namespace for a tag.
func newNamespace() string {
	return rand.Text()
}
