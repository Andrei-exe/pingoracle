package route

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"syscall"
	"unsafe"
)

// Docs: https://learn.microsoft.com/windows/win32/api/iphlpapi/nf-iphlpapi-getbestroute
var (
	iphlpapi         = syscall.NewLazyDLL("iphlpapi.dll")
	procGetBestRoute = iphlpapi.NewProc("GetBestRoute")
)

// ipForwardRow mirrors MIB_IPFORWARDROW: one line of the Windows routing table.
// You can see the whole table with "route print -4".
type ipForwardRow struct {
	Dest      uint32 // IPv4 in network byte order
	Mask      uint32 // IPv4 in network byte order
	Policy    uint32
	NextHop   uint32 // IPv4 in network byte order, 0.0.0.0 when there is no gateway
	IfIndex   uint32
	Type      uint32
	Proto     uint32
	Age       uint32
	NextHopAS uint32
	Metric1   uint32
	Metric2   uint32
	Metric3   uint32
	Metric4   uint32
	Metric5   uint32
}

// Gateway returns the first router on the way to dst, which is normally the
// user's home router. It only reads the routing table and sends nothing.
//
// It returns ErrNoGateway when the packets do not go through a router.
func Gateway(dst netip.Addr) (netip.Addr, error) {
	// You are calling this C function:
	//
	//	DWORD GetBestRoute(DWORD destAddr, DWORD sourceAddr, MIB_IPFORWARDROW *bestRoute);
	//
	// sourceAddr can be 0, which means "any network card".
	if !dst.Is4() {
		return netip.Addr{}, fmt.Errorf("address %v is not ipv4", dst)
	}
	ip := dst.As4()
	addr := binary.NativeEndian.Uint32(ip[:])
	var row ipForwardRow

	code, _, _ := procGetBestRoute.Call(uintptr(addr), 0, uintptr(unsafe.Pointer(&row)))
	if code != 0 {
		return netip.Addr{}, fmt.Errorf("get best route to %s: %w", dst, syscall.Errno(code))
	}

	if row.NextHop == 0 {
		return netip.Addr{}, ErrNoGateway
	}
	var nextIP [4]byte
	binary.NativeEndian.PutUint32(nextIP[:], row.NextHop)
	next := netip.AddrFrom4(nextIP)

	return next, nil
}
