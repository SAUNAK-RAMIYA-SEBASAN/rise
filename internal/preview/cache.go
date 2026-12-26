package preview

import "sync"

// Cache keeps the index of the last file, so that a resize, or a look at the
// same text again, does not go through the whole file. Layouts are not cached:
// only a screenful is made at a time.
type Cache struct {
	mu sync.Mutex
	ix *index
}

// NewCache returns an empty cache. It is safe for concurrent use.
func NewCache() *Cache { return &Cache{} }

// get returns the index of src, or nil. A nil cache is always empty.
func (c *Cache) get(src string) *index {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ix == nil || string(c.ix.src) != src {
		return nil
	}
	return c.ix
}

func (c *Cache) put(ix *index) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ix = ix
}
