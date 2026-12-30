package probe

import (
	"context"
	"net/netip"
	"sync"
	"time"
)

// Watch probes every hop on the way to dst once per Interval, until ctx is done. The
// hops have TTL 1 up to hops, which is the length of the route that Trace found.
//
// It returns one slice for each hop, with its results in the order they were sent.
// Index 0 is TTL 1, index 1 is TTL 2, and so on. A hop without results still has its
// (empty) slice.
//
// All hops are probed at the same time, so a slow or silent one does not hold back the
// others. The first probes go out right away. Interval is measured from the start of
// one probe to the start of the next, so a hop with a ping of 30ms is still probed every
// second, and not every 1.03 seconds. Two probes with the same TTL never start less than
// Interval apart, not even after a slow one. A probe waits at most Interval for its
// answer.
//
// A probe that cannot be sent does not stop Watch. It is recorded as StatusNotSent,
// because it may be the user's Wi-Fi dropping.
//
// When ctx is done, Watch stops waiting and sends nothing more. A probe that is already
// on its way is finished first, and its result counts. No probe is running anymore when
// Watch returns, so the caller can safely close p.
func Watch(ctx context.Context, p Prober, dst netip.Addr, hops int) [][]Result {
	out := make([][]Result, hops)
	var wg sync.WaitGroup
	for hop := range hops {
		wg.Go(func() {
			for ctx.Err() == nil {
				start := time.Now()
				res, err := p.Probe(dst, uint8(hop+1), Interval)
				if err != nil {
					res = Result{Status: StatusNotSent}
				}

				out[hop] = append(out[hop], res)
				select {
				case <-ctx.Done():
				case <-time.After(Interval - time.Since(start)):
				}
			}
		})
	}
	wg.Wait()
	return out
}
