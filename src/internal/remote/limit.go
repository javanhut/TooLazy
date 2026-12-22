package remote

import (
	"sync"
	"time"
)

// bucket allows a burst, and then so many per second.
type bucket struct {
	perSecond, burst float64

	left float64
	at   time.Time
}

func newBucket(perSecond, burst float64) *bucket {
	return &bucket{perSecond: perSecond, burst: burst, left: burst}
}

func (b *bucket) take(now time.Time) bool {
	if !b.at.IsZero() {
		b.left = min(b.burst, b.left+max(0, now.Sub(b.at).Seconds())*b.perSecond)
	}
	b.at = now
	if b.left < 1 {
		return false
	}
	b.left--
	return true
}

// allowance is what one phone may do. It's kept between connections, so that
// connecting again doesn't start it over.
type allowance struct{ messages, tasks, looks *bucket }

func newAllowance() *allowance {
	return &allowance{messages: newBucket(10, 40), tasks: newBucket(0.5, 10), looks: newBucket(1, 4)}
}

const (
	// strikesMax failed attempts within strikesFor block an address for that long.
	strikesMax = 5
	strikesFor = 10 * time.Minute
	// strangersMax connections may be proving who they are at once, and
	// strangersEach from one address.
	strangersMax  = 16
	strangersEach = 4
	// doorMax bounds what's remembered about addresses.
	doorMax = 1024
)

// door decides who gets to try to prove who they are.
type door struct {
	mu      sync.Mutex
	trying  map[string]int
	strikes map[string]strikes
}

type strikes struct {
	count int
	since time.Time
}

func newDoor() *door { return &door{trying: map[string]int{}, strikes: map[string]strikes{}} }

// enter is false for an address that failed too often, or when there are too many.
// Everyone let in has to leave.
func (d *door) enter(from string, now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if had := d.strikes[from]; had.count >= strikesMax && now.Sub(had.since) < strikesFor {
		return false
	}
	total := 0
	for _, count := range d.trying {
		total += count
	}
	if total >= strangersMax || d.trying[from] >= strangersEach {
		return false
	}
	d.trying[from]++
	return true
}

func (d *door) leave(from string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.trying[from]--; d.trying[from] <= 0 {
		delete(d.trying, from)
	}
}

func (d *door) failed(from string, now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for address, had := range d.strikes {
		if now.Sub(had.since) >= strikesFor {
			delete(d.strikes, address)
		}
	}
	had, known := d.strikes[from]
	if !known && len(d.strikes) >= doorMax {
		return
	}
	if had.count++; had.count == 1 || had.count == strikesMax {
		had.since = now // a block lasts from the last failure
	}
	d.strikes[from] = had
}

func (d *door) proved(from string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.strikes, from)
}
