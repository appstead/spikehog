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
	// Wait bounds how long a lookup waits for a read, counted from the read's start.
	Wait time.Duration
	Now  func() time.Time
	// Failed, if set, is told the first error of a row of failed reads.
	Failed func(error)

	table  atomic.Pointer[Table]
	readAt atomic.Int64 // unix nanoseconds of the last finished read

	mu      sync.Mutex // guards the fields below; held only to look at them
	reading *read
	failing bool
}

// read is one read of the table under way; done is closed when it ends.
type read struct {
	started time.Time
	done    chan struct{}
}

const (
	defaultRefresh = 30 * time.Second
	// A new device's first queries come before its neighbour entry; a home-sized dump costs well under a
	// millisecond, so a short wait keeps a kids device on the default profile for only a moment.
	defaultMissRefresh = 250 * time.Millisecond
	// far above what a dump takes, and short enough for a DNS query to wait
	defaultWait = 50 * time.Millisecond
)

// NewCache reads the system table every 30 s, and 250 ms after a miss.
func NewCache() *Cache {
	return &Cache{Read: Read, Refresh: defaultRefresh, MissRefresh: defaultMissRefresh, Wait: defaultWait, Now: time.Now}
}

// MAC returns the MAC address for ip, or "".
func (c *Cache) MAC(ip net.IP) string {
	key := Key(ip)
	if key == "" {
		return ""
	}

	if mac, fresh := c.lookup(key); fresh {
		return mac
	}

	// a browser asks for A and AAAA at once: every lookup waits for the read, or one of the two would be
	// answered as an unknown device's
	c.waitForRead()

	mac, _ := c.lookup(key)

	return mac
}

// lookup finds key in the table in memory; fresh is false when the table is due for a read.
func (c *Cache) lookup(key string) (mac string, fresh bool) {
	t := c.table.Load()
	age := c.Now().Sub(time.Unix(0, c.readAt.Load()))

	if t == nil {
		return "", false
	}

	mac, ok := (*t)[key]

	return mac, age < c.MissRefresh || ok && age < c.Refresh
}

// waitForRead joins the read under way, or starts one, and returns when it ends or has taken Wait.
func (c *Cache) waitForRead() {
	c.mu.Lock()

	r := c.reading
	if r == nil {
		r = &read{started: time.Now(), done: make(chan struct{})}
		c.reading = r

		go c.refresh(r)
	}
	c.mu.Unlock()

	left := c.Wait - time.Since(r.started)
	if left <= 0 {
		return // a read that hangs holds up the first lookups only
	}

	timer := time.NewTimer(left)
	defer timer.Stop()

	select {
	case <-r.done:
	case <-timer.C:
	}
}

// refresh reads the table; an error keeps the old one, and the next lookup after MissRefresh tries again.
func (c *Cache) refresh(r *read) {
	fresh, err := c.Read()

	switch {
	case err == nil:
		c.table.Store(&fresh)
	case c.table.Load() == nil:
		c.table.Store(&Table{})
	}

	c.readAt.Store(c.Now().UnixNano())

	c.mu.Lock()
	first := err != nil && !c.failing
	c.failing = err != nil
	c.reading = nil
	c.mu.Unlock()

	if first && c.Failed != nil {
		c.Failed(err)
	}

	close(r.done)
}
