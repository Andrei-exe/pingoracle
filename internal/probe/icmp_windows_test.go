package probe

import (
	"errors"
	"net/netip"
	"syscall"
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

func TestTraceLoopback(t *testing.T) {
	p, err := NewICMP()
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	localhost := netip.MustParseAddr("127.0.0.240")
	got, err := Trace(t.Context(), p, localhost)
	if err != nil {
		t.Fatal(err)
	}
	// There is no router between this PC and itself, so TTL 1 already arrives.
	if len(got) != 1 || got[0].TTL != 1 || got[0].Result.Status != StatusReply || got[0].Result.From != localhost {
		t.Errorf("got %+v, want one hop with TTL 1 and a reply from %v", got, localhost)
	}
}

// 192.0.2.0/24 is reserved for documentation, so nothing on the internet answers
// from it. The tests below need a network and skip themselves without one.
var nobody = netip.MustParseAddr("192.0.2.1")

func TestProbeTimeout(t *testing.T) {
	p, err := NewICMP()
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	got, err := p.Probe(nobody, MaxTTL, 500*time.Millisecond)
	if errors.Is(err, syscall.Errno(ipReqTimedOut)) {
		t.Fatalf("a timeout must be a Result, not an error: %v", err)
	}
	if err != nil {
		t.Skipf("no network: %v", err)
	}
	if got.Status == StatusError {
		t.Skipf("%v rejected the probe instead of dropping it", got.From)
	}
	if want := (Result{Status: StatusTimeout}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestProbeTTLExpired(t *testing.T) {
	p, err := NewICMP()
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	// With TTL 1 the packet dies at the first router, which is usually the home router.
	got, err := p.Probe(nobody, 1, time.Second)
	if err != nil {
		t.Skipf("no network: %v", err)
	}
	if got.Status == StatusTimeout {
		t.Skip("the first router does not answer expired probes")
	}
	if got.Status != StatusTTLExpired {
		t.Errorf("Status = %v, want StatusTTLExpired (%v)", got.Status, StatusTTLExpired)
	}
	if !got.From.IsValid() || got.From == nobody {
		t.Errorf("From = %v, want the address of the first router", got.From)
	}
}
