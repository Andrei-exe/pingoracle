// Package probe sends ICMP probes and turns the results into statistics.
package probe

import (
	"net/netip"
	"time"
)

// Status says what happened to a single probe.
type Status int

const (
	StatusUnknown    Status = iota // zero value, so a forgotten field is easy to spot
	StatusReply                    // the destination answered
	StatusTTLExpired               // a router on the way answered: this is one traceroute hop
	StatusTimeout                  // nobody answered in time
	StatusError                    // someone answered with an error, e.g. "host unreachable"
	StatusNotSent                  // the probe never left this PC, e.g. because the Wi-Fi is down
)

// Result is the outcome of a single probe.
type Result struct {
	Status Status
	From   netip.Addr    // who answered; not valid on timeout
	RTT    time.Duration // zero on timeout
}

// Prober sends one probe and waits for the outcome.
//
// The ttl is how many routers the packet may cross. Use MaxTTL for a normal ping.
// Sending with ttl 1, 2, 3... is how a traceroute discovers each hop.
//
// A timeout is a normal Result, not an error. An error means the probe could not
// be sent at all.
type Prober interface {
	Probe(dst netip.Addr, ttl uint8, timeout time.Duration) (Result, error)
}

// MaxTTL is high enough to reach any host on the internet.
const MaxTTL = 128
