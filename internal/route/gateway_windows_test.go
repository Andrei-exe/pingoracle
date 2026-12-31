package route

import (
	"errors"
	"net"
	"net/netip"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

func TestForwardRowSize(t *testing.T) {
	if got := unsafe.Sizeof(ipForwardRow{}); got != 56 {
		t.Errorf("ipForwardRow is %d bytes, Windows expects 56", got)
	}
}

// outgoingNetwork returns our own address and network on the card that leads to dst.
// It does not use GetBestRoute, so it can check the answer of Gateway.
func outgoingNetwork(t *testing.T, dst netip.Addr) netip.Prefix {
	t.Helper()

	// Connecting a UDP socket sends nothing. Windows only picks the card it would use.
	conn, err := net.Dial("udp4", netip.AddrPortFrom(dst, 9).String())
	if err != nil {
		t.Skipf("no network: %v", err)
	}
	defer conn.Close()
	local := conn.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap()

	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, addr := range addrs {
		if prefix, err := netip.ParsePrefix(addr.String()); err == nil && prefix.Addr() == local {
			return prefix
		}
	}
	t.Fatalf("no network card has the address %v", local)
	return netip.Prefix{}
}

func TestGateway(t *testing.T) {
	// 192.0.2.0/24 is reserved for documentation, so it is never a local network.
	dst := netip.MustParseAddr("192.0.2.1")
	network := outgoingNetwork(t, dst)
	if network.IsSingleIP() {
		t.Skipf("%v has no neighbours, so this is probably a VPN without a gateway", network)
	}

	got, err := Gateway(dst)
	if err != nil {
		t.Fatalf("got error %v, want a gateway inside %v", err, network)
	}
	// We hand packets to the gateway directly, so it must be in the same network as us.
	// If the bytes look reversed, check the byte order when reading NextHop.
	if !network.Contains(got) {
		t.Errorf("got %v, want an address inside %v", got, network)
	}
	if got == network.Addr() {
		t.Errorf("got %v, which is this PC and not the router", got)
	}
}

func TestGatewayLocalDestination(t *testing.T) {
	// All of 127.0.0.0/8 is this PC, so there is no router on the way.
	// With its bytes reversed this is 240.0.0.127, which has no route at all.
	// If you get "network location cannot be reached", check the byte order of dst.
	got, err := Gateway(netip.MustParseAddr("127.0.0.240"))
	if !errors.Is(err, ErrNoGateway) {
		t.Errorf("got %v and error %v, want ErrNoGateway", got, err)
	}
}

func TestGatewayNoRoute(t *testing.T) {
	// 240.0.0.0/4 is reserved, so Windows has no route to it.
	got, err := Gateway(netip.MustParseAddr("240.0.0.1"))
	if err == nil {
		t.Fatalf("got %v and no error, want an error", got)
	}
	if errors.Is(err, ErrNoGateway) {
		t.Errorf("got ErrNoGateway, but here Windows has no route at all")
	}
	if !strings.Contains(err.Error(), "240.0.0.1") {
		t.Errorf("error %q does not say which address has no route", err)
	}
	// The caller must be able to see why Windows refused.
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		t.Fatalf("error %q does not wrap the Windows error code", err)
	}
	if errno == 0 {
		t.Errorf("error %q wraps code 0, which means success: is this the right error value?", err)
	}
}

func TestGatewayRejectsIPv6(t *testing.T) {
	for _, dst := range []netip.Addr{netip.IPv6Loopback(), {}} {
		if got, err := Gateway(dst); err == nil {
			t.Errorf("Gateway(%v) = %v and no error, want an error", dst, got)
		}
	}
}
