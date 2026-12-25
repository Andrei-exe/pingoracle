package probe

import (
	"errors"
	"net/netip"
	"syscall"
	"time"
)

// Windows sends ICMP for us through iphlpapi.dll, the same way ping.exe does.
// Raw sockets would need administrator rights. This does not.
//
// Docs: https://learn.microsoft.com/windows/win32/api/icmpapi/nf-icmpapi-icmpsendecho
var (
	iphlpapi            = syscall.NewLazyDLL("iphlpapi.dll")
	procIcmpCreateFile  = iphlpapi.NewProc("IcmpCreateFile")
	procIcmpSendEcho    = iphlpapi.NewProc("IcmpSendEcho")
	procIcmpCloseHandle = iphlpapi.NewProc("IcmpCloseHandle")
)

// Status codes used by the ICMP API.
const (
	ipSuccess           = 0
	ipReqTimedOut       = 11010
	ipTTLExpiredTransit = 11013
)

// ipOptionInformation mirrors IP_OPTION_INFORMATION on 64-bit Windows.
type ipOptionInformation struct {
	TTL         uint8
	TOS         uint8
	Flags       uint8
	OptionsSize uint8
	OptionsData uintptr
}

// icmpEchoReply mirrors ICMP_ECHO_REPLY on 64-bit Windows.
type icmpEchoReply struct {
	Address       uint32 // IPv4 in network byte order
	Status        uint32
	RoundTripTime uint32 // whole milliseconds
	DataSize      uint16
	Reserved      uint16
	Data          uintptr
	Options       ipOptionInformation
}

// ICMP sends probes through the Windows ICMP API. Create it with NewICMP and
// call Close when done.
type ICMP struct {
	handle syscall.Handle
}

var _ Prober = (*ICMP)(nil) // the compiler checks that ICMP is a Prober

// NewICMP opens a handle to the ICMP API.
func NewICMP() (*ICMP, error) {
	h, _, err := procIcmpCreateFile.Call()
	if syscall.Handle(h) == syscall.InvalidHandle {
		return nil, err
	}
	return &ICMP{handle: syscall.Handle(h)}, nil
}

// Close releases the handle.
func (p *ICMP) Close() error {
	if ok, _, err := procIcmpCloseHandle.Call(uintptr(p.handle)); ok == 0 {
		return err
	}
	return nil
}

// Probe implements Prober. It blocks until an answer arrives or the timeout passes.
func (p *ICMP) Probe(dst netip.Addr, ttl uint8, timeout time.Duration) (Result, error) {
	// TODO(andrei): ROADMAP 0.4
	//
	// You are calling this C function:
	//
	//	DWORD IcmpSendEcho(HANDLE handle, IPAddr dst, void *data, WORD dataSize,
	//	                   IP_OPTION_INFORMATION *opts, void *reply, DWORD replySize,
	//	                   DWORD timeoutMs);
	//
	// Steps:
	//   1. Reject anything that is not IPv4.
	//   2. Turn dst into a uint32 whose bytes in memory are in network order.
	//      Think about what that means on a little-endian CPU (encoding/binary helps).
	//   3. Set the TTL in an ipOptionInformation.
	//   4. Allocate the reply buffer. It must fit one icmpEchoReply, plus your data,
	//      plus 8 bytes for an ICMP error.
	//   5. Call procIcmpSendEcho. Convert pointers with uintptr(unsafe.Pointer(x))
	//      inside the call itself, or the garbage collector may lose track of them.
	//   6. A return value of 0 means no reply. The error is then a syscall.Errno,
	//      and ipReqTimedOut is a normal timeout, not a failure.
	//   7. Otherwise read the icmpEchoReply from the buffer and map its Status.
	return Result{}, errors.New("probe.ICMP.Probe: not implemented yet (ROADMAP 0.4)")
}
