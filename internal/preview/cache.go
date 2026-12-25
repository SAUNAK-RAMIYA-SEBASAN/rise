package preview

import (
	"hash/maphash"
	"sync"
)

// cacheLimit bounds each of the cache's two generations, in bytes.
const cacheLimit = 32 << 20

type cacheKey struct {
	a, b  uint64
	width int32
}

// Cache keeps rendered blocks so that an edit only re-renders what changed.
type Cache struct {
	mu        sync.Mutex
	seedA     maphash.Seed
	seedB     maphash.Seed
	now, old  map[cacheKey]*block
	size      int // estimated bytes in now
	limit     int
	hits, all int
}

// NewCache returns an empty cache. It is safe for concurrent use.
func NewCache() *Cache {
	return &Cache{
		seedA: maphash.MakeSeed(),
		seedB: maphash.MakeSeed(),
		now:   map[cacheKey]*block{},
		limit: cacheLimit,
	}
}

func (c *Cache) key(width int, kind, refs string, src []byte) cacheKey {
	sum := func(seed maphash.Seed) uint64 {
		var h maphash.Hash
		h.SetSeed(seed)
		h.WriteString(kind)
		h.WriteByte(0)
		h.WriteString(refs)
		h.WriteByte(0)
		h.Write(src)
		return h.Sum64()
	}
	return cacheKey{sum(c.seedA), sum(c.seedB), int32(width)}
}

func (c *Cache) get(k cacheKey) *block {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.all++
	b := c.now[k]
	if b == nil {
		if b = c.old[k]; b != nil {
			c.add(k, b) // still in use, so keep it for another generation
		}
	}
	if b != nil {
		c.hits++
	}
	return b
}

func (c *Cache) put(k cacheKey, b *block) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.add(k, b)
}

func (c *Cache) add(k cacheKey, b *block) {
	if _, ok := c.now[k]; ok {
		return
	}
	n := b.size()
	if n > c.limit/2 {
		return
	}
	if c.size+n > c.limit {
		c.old, c.now, c.size = c.now, map[cacheKey]*block{}, 0
	}
	c.now[k] = b
	c.size += n
}
