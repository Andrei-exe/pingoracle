//go:build !windows

package route

import (
	"errors"
	"net/netip"
)

// Gateway always fails on this system. This stub keeps the project building.
func Gateway(netip.Addr) (netip.Addr, error) {
	return netip.Addr{}, errors.New("route: finding the gateway is only supported on Windows for now")
}
