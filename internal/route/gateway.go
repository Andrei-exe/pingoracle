// Package route works out who owns each part of the way to a relay: the user's
// home, the ISP, the networks beyond it, or Valve.
package route

import "errors"

// ErrNoGateway means that Windows sends the packets straight to the destination,
// without a router in between. This happens inside the local network, and also
// with some VPNs.
var ErrNoGateway = errors.New("route: no gateway on the way to this address")
