//go:build !windows

package probe

import (
	"errors"
	"net/netip"
	"time"
)

// ICMP is only available on Windows for now. This stub keeps the project
// building on other systems.
type ICMP struct{}

var errUnsupported = errors.New("probe: ICMP is only supported on Windows for now")

// NewICMP always fails on this system.
func NewICMP() (*ICMP, error) { return nil, errUnsupported }

// Close does nothing.
func (p *ICMP) Close() error { return nil }

// Probe always fails on this system.
func (p *ICMP) Probe(netip.Addr, uint8, time.Duration) (Result, error) {
	return Result{}, errUnsupported
}
