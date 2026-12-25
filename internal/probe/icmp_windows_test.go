package probe

import (
	"net/netip"
	"testing"
	"time"
	"unsafe"
)

func TestStructSizes(t *testing.T) {
	if got := unsafe.Sizeof(icmpEchoReply{}); got != 40 {
		t.Errorf("icmpEchoReply is %d bytes, Windows expects 40", got)
	}
	if got := unsafe.Sizeof(ipOptionInformation{}); got != 16 {
		t.Errorf("ipOptionInformation is %d bytes, Windows expects 16", got)
	}
}

func TestProbeLoopback(t *testing.T) {
	p, err := NewICMP()
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	// All of 127.0.0.0/8 is this PC. We do not use 127.0.0.1, because with its bytes
	// reversed it is 1.0.0.127: a real host that answers, so the bug could go unseen.
	// Reversed, this one is 240.0.0.127, which is reserved and can never answer.
	localhost := netip.MustParseAddr("127.0.0.240")
	got, err := p.Probe(localhost, MaxTTL, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusReply {
		t.Errorf("Status = %v, want StatusReply (%v)", got.Status, StatusReply)
	}
	// If this shows 240.0.0.127, the byte order is reversed when reading the reply.
	if got.From != localhost {
		t.Errorf("From = %v, want %v", got.From, localhost)
	}

	if _, err := p.Probe(netip.IPv6Loopback(), MaxTTL, time.Second); err == nil {
		t.Error("got no error for an IPv6 address, want one")
	}
}
