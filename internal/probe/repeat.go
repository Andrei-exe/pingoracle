package probe

import (
	"context"
	"errors"
	"net/netip"
	"time"
)

// Interval is the time between two probes to the same target. It is fixed, so no
// caller can flood a relay by accident.
const Interval = time.Second

// Repeat sends count probes to dst, one per Interval, and returns the results in
// the order they were sent.
//
// The first probe goes out right away, and there is no wait after the last one.
// Two probes never start less than Interval apart, not even after a slow one.
//
// When ctx is done, Repeat stops waiting and returns the results so far. That is
// not an error: Ctrl+C should still show the numbers we already have.
//
// If a probe cannot be sent, Repeat stops and returns the results so far together
// with the error.
func Repeat(ctx context.Context, p Prober, dst netip.Addr, count int) ([]Result, error) {
	// TODO(andrei): ROADMAP 0.5
	return nil, errors.New("probe: Repeat is not implemented yet (ROADMAP 0.5)")
}
