package route

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/Andrei-exe/pingoracle/internal/probe"
)

// The ISP and the carrier are made up. Their addresses and AS numbers are reserved
// for documentation. The ISP has two networks, and 203.0.113.200 is in the second one.
const zoneLines = "" +
	"146.66.155.0\t146.66.155.255\t32590\tUS\tVALVE-CORPORATION - Valve Corporation\n" +
	"198.51.100.0\t198.51.100.255\t64501\tSE\tCARRIER Example Carrier AB\n" +
	"203.0.113.0\t203.0.113.127\t64500\tRO\tISP-FIXED Example Telecom S.A.\n" +
	"203.0.113.128\t203.0.113.255\t64502\tRO\tISP-MOBILE - Example Telecom S.A.\n"

var (
	testISP       = AS{64500, "ISP-FIXED Example Telecom S.A."}
	testISPMobile = AS{64502, "ISP-MOBILE - Example Telecom S.A."}
	testCarrier   = AS{64501, "CARRIER Example Carrier AB"}
)

// hopsFrom builds a trace from text. A star is a silent hop, and an exclamation mark
// means that the hop answered as the destination.
func hopsFrom(t *testing.T, route string) []probe.Hop {
	t.Helper()
	var hops []probe.Hop
	for i, field := range strings.Fields(route) {
		res := probe.Result{Status: probe.StatusTimeout}
		if field != "*" {
			ip, arrived := strings.CutSuffix(field, "!")
			res = probe.Result{Status: probe.StatusTTLExpired, From: netip.MustParseAddr(ip)}
			if arrived {
				res.Status = probe.StatusReply
			}
		}
		hops = append(hops, probe.Hop{TTL: uint8(i + 1), Result: res})
	}
	return hops
}

func TestLabelHops(t *testing.T) {
	table, err := ParseASTable(strings.NewReader(zoneLines))
	if err != nil {
		t.Fatal(err)
	}
	const home = "192.168.1.1"

	tests := []struct {
		name    string
		route   string
		gateway string // empty if there is none
		isp     AS
		table   *ASTable
		want    string
	}{
		{
			"every zone",
			"192.168.1.1 203.0.113.1 198.51.100.1 146.66.155.1 146.66.155.66!", home, testISP, table,
			"Home ISP Beyond Valve Valve",
		},
		{
			"private hops after the router are the ISP",
			"192.168.1.1 10.7.0.1 172.27.0.1 100.64.0.1 203.0.113.1 146.66.155.66!", home, testISP, table,
			"Home ISP ISP ISP ISP Valve",
		},
		{
			"ISP with two networks",
			"192.168.1.1 203.0.113.1 203.0.113.200 198.51.100.1 146.66.155.66!", home, testISP, table,
			"Home ISP ISP Beyond Valve",
		},
		{
			// The ISP hides its public routers, so the first public hop is the carrier.
			"the first public network is not the ISP",
			"192.168.1.1 172.27.0.1 * 198.51.100.1 198.51.100.2 * 146.66.155.66!", home, testISP, table,
			"Home ISP Unknown Beyond Beyond Unknown Valve",
		},
		{
			"edges of the private ranges",
			"192.168.1.1 172.16.0.0 172.31.255.255 100.64.0.0 100.127.255.255 10.255.255.255 146.66.155.66!", home, testISP, table,
			"Home ISP ISP ISP ISP ISP Valve",
		},
		{
			"just outside the private ranges",
			"192.168.1.1 172.32.0.0 146.66.155.66!", home, testISP, table,
			"Home Unknown Valve",
		},
		{
			"just outside the shared range",
			"192.168.1.1 100.128.0.0 146.66.155.66!", home, testISP, table,
			"Home Unknown Valve",
		},
		{
			"maybe a second router at home",
			"192.168.0.1 192.168.1.1 203.0.113.1 146.66.155.66!", "192.168.0.1", testISP, table,
			"Home Unknown ISP Valve",
		},
		{
			"private hop far from home",
			"192.168.1.1 203.0.113.1 198.51.100.1 10.0.0.1 146.66.155.66!", home, testISP, table,
			"Home ISP Beyond Unknown Valve",
		},
		{
			// An internet exchange has public addresses, but they belong to nobody.
			"private hop after a public one without an owner",
			"192.168.1.1 192.0.2.1 10.0.0.1 146.66.155.66!", home, testISP, table,
			"Home Unknown Unknown Valve",
		},

		// Unknown hops between two known ones.
		{
			"gap inside the ISP",
			"192.168.1.1 10.7.0.1 * * 203.0.113.1 146.66.155.66!", home, testISP, table,
			"Home ISP ISP ISP ISP Valve",
		},
		{
			"gap inside the carrier, with a silent hop and a private one",
			"192.168.1.1 198.51.100.1 * 10.0.0.1 198.51.100.2 146.66.155.66!", home, testISP, table,
			"Home Beyond Beyond Beyond Beyond Valve",
		},
		{
			"gap inside Valve",
			"192.168.1.1 146.66.155.1 * 146.66.155.66!", home, testISP, table,
			"Home Valve Valve Valve",
		},
		{
			"gap between two zones",
			"192.168.1.1 * 203.0.113.1 * * 146.66.155.66!", home, testISP, table,
			"Home Unknown ISP Unknown Unknown Valve",
		},
		{
			// The gap ends in another zone, even if the ISP shows up again later.
			"back to the ISP after the carrier",
			"192.168.1.1 203.0.113.1 * 198.51.100.1 * 203.0.113.2 146.66.155.66!", home, testISP, table,
			"Home ISP Unknown Beyond Unknown ISP Valve",
		},

		// The first hop.
		{
			"silent router",
			"* 10.7.0.1 146.66.155.66!", home, testISP, table,
			"Home ISP Valve",
		},
		{
			"router in 10.0.0.0/8",
			"10.0.0.1 203.0.113.1 146.66.155.66!", "10.0.0.1", testISP, table,
			"Home ISP Valve",
		},
		{
			"connected directly to the ISP",
			"203.0.113.1 203.0.113.2 146.66.155.66!", "203.0.113.1", testISP, table,
			"ISP ISP Valve",
		},
		{
			"connected directly to an ISP that shares addresses",
			"100.64.0.1 203.0.113.2 146.66.155.66!", "100.64.0.1", testISP, table,
			"ISP ISP Valve",
		},
		{
			"no gateway",
			"203.0.113.1 146.66.155.66!", "", testISP, table,
			"ISP Valve",
		},

		// The end of the route.
		{
			"relay outside Valve's network",
			"192.168.1.1 203.0.113.1 198.51.100.1 198.51.100.66!", home, testISP, table,
			"Home ISP Beyond Valve",
		},
		{
			"the relay does not answer",
			"192.168.1.1 203.0.113.1 * *", home, testISP, table,
			"Home ISP Unknown Unknown",
		},
		{"no hops", "", home, testISP, table, ""},

		// Missing information.
		{
			"ISP not known",
			"192.168.1.1 10.7.0.1 203.0.113.1 198.51.100.1 146.66.155.1 146.66.155.66!", home, AS{}, table,
			"Home ISP Unknown Unknown Valve Valve",
		},
		{
			// Two unknown owners are not the same owner.
			"ISP not known, with hops that nobody owns",
			"192.168.1.1 * 192.0.2.1 198.51.100.1 * 146.66.155.66!", home, AS{}, table,
			"Home Unknown Unknown Unknown Unknown Valve",
		},
		{
			"no table",
			"192.168.1.1 10.7.0.1 203.0.113.1 198.51.100.1 146.66.155.1 146.66.155.66!", home, testISP, nil,
			"Home ISP Unknown Unknown Unknown Valve",
		},
		{
			"no table and ISP not known",
			"192.168.1.1 * 203.0.113.1 198.51.100.1 146.66.155.66!", home, AS{}, nil,
			"Home Unknown Unknown Unknown Valve",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gateway netip.Addr
			if tt.gateway != "" {
				gateway = netip.MustParseAddr(tt.gateway)
			}
			var zones []string
			for _, label := range LabelHops(hopsFrom(t, tt.route), gateway, tt.isp, tt.table) {
				zones = append(zones, label.Zone.String())
			}
			if got := strings.Join(zones, " "); got != tt.want {
				t.Errorf("route %s\n got %s\nwant %s", tt.route, got, tt.want)
			}
		})
	}
}

func TestLabelHopsOwners(t *testing.T) {
	table, err := ParseASTable(strings.NewReader(zoneLines))
	if err != nil {
		t.Fatal(err)
	}
	valve := AS{valveASN, "VALVE-CORPORATION - Valve Corporation"}

	hops := hopsFrom(t, "192.168.1.1 10.7.0.1 * 203.0.113.1 203.0.113.200 198.51.100.1 146.66.155.66!")
	gateway := netip.MustParseAddr("192.168.1.1")

	// A gap gets a zone, but we still do not know who owns it. The owner also stays
	// visible when we do not know the ISP.
	want := []AS{{}, {}, {}, testISP, testISPMobile, testCarrier, valve}
	for _, isp := range []AS{testISP, {}} {
		got := LabelHops(hops, gateway, isp, table)
		if len(got) != len(want) {
			t.Fatalf("isp %d: got %d labels, want %d", isp.Number, len(got), len(want))
		}
		for i := range want {
			if got[i].AS != want[i] {
				t.Errorf("isp %d, hop %d: owner = %+v, want %+v", isp.Number, i+1, got[i].AS, want[i])
			}
		}
	}
}

func TestSameOwner(t *testing.T) {
	orange := AS{9050, "RTD Orange Romania S.A."}

	// Most of these are real names from the table.
	tests := []struct {
		name string
		a, b AS
		want bool
	}{
		{"same network", orange, orange, true},
		{"same number, renamed", orange, AS{9050, "ORANGE-RO Orange Romania"}, true},
		{"two networks of one ISP", orange, AS{8953, "ASN-ORANGE-ROMANIA Orange Romania S.A."}, true},
		{"with a dash", AS{7015, "COMCAST-7015 - Comcast Cable Communications, LLC"}, AS{33667, "CMCS - Comcast Cable Communications, LLC"}, true},
		{"dash and space", AS{1, "ONE - Example Telecom"}, AS{2, "TWO Example Telecom"}, true},
		{"different owners", orange, AS{1299, "TWELVE99 Arelion Sweden AB"}, false},
		{"only the last word is the same", orange, AS{12302, "Vodafone_Ro Vodafone Romania S.A."}, false},
		{"same group, other company", orange, AS{5511, "Opentransit Orange S.A."}, false},
		{"short names only", AS{1, "ONE"}, AS{2, "TWO"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.a.sameOwner(tt.b); got != tt.want {
				t.Errorf("%v and %v: got %v, want %v", tt.a, tt.b, got, tt.want)
			}
			if got := tt.b.sameOwner(tt.a); got != tt.want {
				t.Errorf("%v and %v, swapped: got %v, want %v", tt.b, tt.a, got, tt.want)
			}
		})
	}
}
