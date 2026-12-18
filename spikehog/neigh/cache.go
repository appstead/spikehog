package neigh

import (
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// Cache answers MAC lookups on the DNS path from a table read at most every Refresh, or MissRefresh
// after a lookup found nothing (a device that just joined).
type Cache struct {
	Read        func() (Table, error)
	Refresh     time.Duration
	MissRefresh time.Duration
	Now         func() time.Time

	table  atomic.Pointer[Table]
	readAt atomic.Int64 // unix nanoseconds of the last read
	mu     sync.Mutex   // one reader at a time; lookups never wait for it
}

const (
	defaultRefresh = 30 * time.Second
	// A new device's first queries come before its neighbour entry; a home-sized dump costs well under a
	// millisecond, so a short wait keeps a kids device on the default profile for only a moment.
	defaultMissRefresh = 250 * time.Millisecond
)

// NewCache reads the system table every 30 s, and 250 ms after a miss.
func NewCache() *Cache {
	return &Cache{Read: Read, Refresh: defaultRefresh, MissRefresh: defaultMissRefresh, Now: time.Now}
}

// MAC returns the MAC address for ip, or "".
func (c *Cache) MAC(ip net.IP) string {
	key := Key(ip)
	if key == "" {
		return ""
	}

	t := c.table.Load()
	age := c.Now().Sub(time.Unix(0, c.readAt.Load()))

	if t != nil {
		if mac, ok := (*t)[key]; ok && age < c.Refresh {
			return mac
		}

		if age < c.MissRefresh {
			return (*t)[key]
		}
	}

	if !c.mu.TryLock() {
		if t == nil {
			return ""
		}

		return (*t)[key]
	}
	defer c.mu.Unlock()

	// a read error keeps the old table; the next lookup after MissRefresh tries again
	c.readAt.Store(c.Now().UnixNano())

	if fresh, err := c.Read(); err == nil {
		c.table.Store(&fresh)
		t = &fresh
	}

	if t == nil {
		return ""
	}

	return (*t)[key]
}
