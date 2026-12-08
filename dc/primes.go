// Package dc holds the job, the chunk scheduler and the ASCII rack view
// for Pocket Data Center. It has no browser code, so it can be tested
// with plain `go test`.
package dc

import "math"

// Counter counts primes in a range with a segmented sieve. It keeps its
// buffers between calls so a device can work through many chunks without
// allocating new memory each time.
type Counter struct {
	base []int  // primes up to sqrt of the largest number seen so far
	upTo int    // base holds every prime <= upTo
	buf  []bool // composite flags for the current segment
}

// growBase makes sure c.base holds every prime up to limit.
func (c *Counter) growBase(limit int) {
	if limit <= c.upTo {
		return
	}
	if limit < 2*c.upTo {
		limit = 2 * c.upTo
	}
	composite := make([]bool, limit+1)
	c.base = c.base[:0]
	for i := 2; i <= limit; i++ {
		if composite[i] {
			continue
		}
		c.base = append(c.base, i)
		for j := i * i; j <= limit; j += i {
			composite[j] = true
		}
	}
	c.upTo = limit
}

// Count returns how many primes p satisfy lo <= p < hi.
func (c *Counter) Count(lo, hi int) int {
	if lo < 2 {
		lo = 2
	}
	if hi <= lo {
		return 0
	}
	c.growBase(int(math.Sqrt(float64(hi))) + 1)
	size := hi - lo
	if cap(c.buf) < size {
		c.buf = make([]bool, size)
	}
	buf := c.buf[:size]
	for i := range buf {
		buf[i] = false
	}
	for _, p := range c.base {
		if p*p >= hi {
			break
		}
		start := (lo + p - 1) / p * p
		if start < p*p {
			start = p * p
		}
		for j := start; j < hi; j += p {
			buf[j-lo] = true
		}
	}
	n := 0
	for _, isComposite := range buf {
		if !isComposite {
			n++
		}
	}
	return n
}

// Known holds published prime counts, so the page can show that the
// combined answer is right and not just a number.
var Known = map[int]int{
	10_000:         1_229,
	1_000_000:      78_498,
	10_000_000:     664_579,
	100_000_000:    5_761_455,
	1_000_000_000:  50_847_534,
	10_000_000_000: 455_052_511,
}
