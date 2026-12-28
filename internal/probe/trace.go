package probe

import (
	"context"
	"fmt"
	"net/netip"
	"time"
)

const (
	// maxHops is where Trace gives up, the same as tracert.
	maxHops = 30

	// hopTries is how many probes a silent hop gets. A single lost probe does not
	// mean that the router never answers.
	hopTries = 3
)

// Hop is one step on the route to a destination.
type Hop struct {
	TTL    uint8
	Result Result // StatusTimeout means the hop stayed silent
}

// Trace finds the route to dst. It sends probes with TTL 1, 2, 3... and returns one
// Hop for each TTL, in order.
//
// It stops after the hop where dst answers (StatusReply), after a hop that answers
// with an error (StatusError), or after maxHops. If dst answered, the last hop has
// StatusReply. Not reaching dst is not an error.
//
// A silent hop does not end the trace, because many routers ignore probes but still
// forward traffic. It gets up to hopTries probes, and the first answer counts. Two
// probes with the same TTL never start less than Interval apart. Do not rely on the
// probe timeout for that: Windows sometimes reports a timeout too early. There is no
// wait before moving on to the next TTL, because that is a different router.
//
// When ctx is done, Trace stops waiting and returns the hops so far, without an
// error. If a probe cannot be sent, it returns the hops so far together with the
// error. In both cases, a hop that was not finished is left out: we do not know yet
// if it is silent.
func Trace(ctx context.Context, p Prober, dst netip.Addr) ([]Hop, error) {
	var hops []Hop
	for ttl := uint8(1); ttl <= maxHops; ttl++ {
		var start time.Time
		var res Result
		var err error
		for try := range hopTries {
			if try > 0 {
				select {
				case <-ctx.Done():
				case <-time.After(Interval - time.Since(start)):
				}
			}
			if ctx.Err() != nil {
				return hops, nil
			}
			start = time.Now()
			res, err = p.Probe(dst, ttl, time.Second)
			if err != nil {
				return hops, fmt.Errorf("trace hop %d: %w", ttl, err)
			}
			if res.Status != StatusTimeout {
				break
			}
		}
		hops = append(hops, Hop{
			TTL:    ttl,
			Result: res,
		})
		if res.Status == StatusReply || res.Status == StatusError {
			break
		}
	}
	return hops, nil
}
