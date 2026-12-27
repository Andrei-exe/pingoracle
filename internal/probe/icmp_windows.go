package probe

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"syscall"
	"time"
	"unsafe"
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

const payloadSize = 32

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
	// You are calling this C function:
	//
	//	DWORD IcmpSendEcho(HANDLE handle, IPAddr dst, void *data, WORD dataSize,
	//	                   IP_OPTION_INFORMATION *opts, void *reply, DWORD replySize,
	//	                   DWORD timeoutMs);
	//
	if !dst.Is4() {
		return Result{}, fmt.Errorf("address %v is not ipv4", dst)
	}
	ip := dst.As4()
	addr := binary.NativeEndian.Uint32(ip[:])

	options := ipOptionInformation{TTL: ttl}
	payload := make([]byte, payloadSize)

	replySize := unsafe.Sizeof(icmpEchoReply{}) + payloadSize + 8 // 8 = error buffer
	replyBuffer := make([]byte, replySize)

	n, _, err := procIcmpSendEcho.Call(uintptr(p.handle), uintptr(addr), uintptr(unsafe.Pointer(&payload[0])),
		payloadSize, uintptr(unsafe.Pointer(&options)), uintptr(unsafe.Pointer(&replyBuffer[0])),
		replySize, uintptr(timeout.Milliseconds()))
	if n == 0 {
		if errors.Is(err, syscall.Errno(ipReqTimedOut)) {
			return Result{Status: StatusTimeout}, nil
		}
		return Result{}, fmt.Errorf("send icmp echo to %v: %w", dst, err)
	}
	reply := (*icmpEchoReply)(unsafe.Pointer(&replyBuffer[0]))

	var status Status
	switch reply.Status {
	case ipSuccess:
		status = StatusReply
	case ipTTLExpiredTransit:
		status = StatusTTLExpired
	default:
		status = StatusError
	}

	var fromIP [4]byte
	binary.NativeEndian.PutUint32(fromIP[:], reply.Address)
	from := netip.AddrFrom4(fromIP)
	rtt := time.Duration(reply.RoundTripTime) * time.Millisecond

	return Result{
		Status: status,
		From:   from,
		RTT:    rtt,
	}, nil
}
