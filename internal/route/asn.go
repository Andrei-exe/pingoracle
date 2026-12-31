package route

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"sort"
	"strconv"
	"strings"
)

// AS is a network run by one organization, such as an ISP or Valve. The internet
// is made of these networks, and each one has its own number (the ASN).
type AS struct {
	Number uint32
	Name   string // for example "VALVE-CORPORATION - Valve Corporation"
}

// ASTable knows which network each public IPv4 address belongs to. It works
// offline, so the addresses we look up never leave the PC.
type ASTable struct {
	ranges []asRange // sorted, without overlaps
}

// asRange is one line of the table. Both start and end belong to the range.
type asRange struct {
	start uint32
	end   uint32
	as    AS
}

// parseIPv4 reads an address such as "1.0.0.255" and returns it as a number.
func parseIPv4(s string) (uint32, error) {
	ip, err := netip.ParseAddr(s)
	if err != nil {
		return 0, err
	}
	if !ip.Is4() {
		return 0, fmt.Errorf("address %v is not ipv4", ip)
	}
	return ipToUint32(ip), nil
}

// ipToUint32 turns an address into a number, so that addresses can be compared
// quickly. Check that ip is IPv4 before calling it, because As4 panics otherwise.
func ipToUint32(ip netip.Addr) uint32 {
	addr := ip.As4()
	return binary.BigEndian.Uint32(addr[:])
}

// ParseASTable reads the IPv4 table from https://iptoasn.com, already unzipped.
// Each line has 5 fields separated by tabs, and both ends belong to the range:
//
//	range_start  range_end  AS_number  country_code  AS_description
//
// Ranges are sorted and never overlap, but there can be gaps between them. A table
// that breaks these rules is rejected, because Lookup would give wrong answers.
// So is an empty one. For a bad line, the error says which one, as in "line 2".
func ParseASTable(r io.Reader) (*ASTable, error) {
	table := &ASTable{}
	scanner := bufio.NewScanner(r)
	for line := 1; scanner.Scan(); line++ {
		fields := strings.Split(scanner.Text(), "\t")
		if len(fields) != 5 {
			return nil, fmt.Errorf("line %d: got %d fields, want 5", line, len(fields))
		}
		rangeStart, err := parseIPv4(fields[0])
		if err != nil {
			return nil, fmt.Errorf("line %d: range start: %w", line, err)
		}
		rangeEnd, err := parseIPv4(fields[1])
		if err != nil {
			return nil, fmt.Errorf("line %d: range end: %w", line, err)
		}
		asNumber, err := strconv.ParseUint(fields[2], 10, 32)
		if err != nil {
			return nil, fmt.Errorf("line %d: AS number: %w", line, err)
		}

		if rangeEnd < rangeStart {
			return nil, fmt.Errorf("line %d: range ends before it starts", line)
		}
		if len(table.ranges) > 0 && rangeStart <= table.ranges[len(table.ranges)-1].end {
			return nil, fmt.Errorf("line %d: range is not after the previous one", line)
		}
		table.ranges = append(table.ranges, asRange{
			start: rangeStart,
			end:   rangeEnd,
			as: AS{
				Number: uint32(asNumber),
				Name:   fields[4],
			},
		})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read AS table: %w", err)
	}
	if len(table.ranges) == 0 {
		return nil, errors.New("AS table is empty")
	}
	return table, nil
}

// Lookup returns the network that owns ip. It returns false when nobody does: the
// address is private, is not IPv4, is missing from the table, or has AS number 0,
// which the table uses for "Not routed".
func (t *ASTable) Lookup(ip netip.Addr) (AS, bool) {
	if !ip.Is4() {
		return AS{}, false
	}
	addr := ipToUint32(ip)

	// The first range that ends at ip or after it is the only one that can hold it.
	i := sort.Search(len(t.ranges), func(i int) bool {
		return t.ranges[i].end >= addr
	})
	if i == len(t.ranges) {
		return AS{}, false // after the whole table
	}
	if t.ranges[i].start > addr {
		return AS{}, false // in a gap between two ranges
	}
	if t.ranges[i].as.Number == 0 {
		return AS{}, false // not routed
	}
	return t.ranges[i].as, true
}
