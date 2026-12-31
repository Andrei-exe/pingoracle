package route

import (
	"errors"
	"io"
	"net/netip"
	"strings"
	"testing"
	"testing/iotest"
)

// asLines are real lines from the table. Most of the table is left out, so there
// are gaps between them.
const asLines = "" +
	"1.0.0.0\t1.0.0.255\t13335\tUS\tCLOUDFLARENET - Cloudflare, Inc.\n" +
	"1.0.1.0\t1.0.3.255\t0\tNone\tNot routed\n" +
	"1.0.4.0\t1.0.7.255\t38803\tAU\tGTELECOM-AS-AP - Gtelecom Pty Ltd\n" +
	"1.0.136.0\t1.0.180.255\t23969\tTH\tTOT-NET - TOT Public Company Limited\n" +
	"2.27.57.0\t2.27.57.255\t207513\tUA\tHOSTOFF LLC \"HOSTOFF CSL\"\n" +
	"2.56.170.0\t2.56.170.255\t213300\tDE\taccompio-smartec-AS accompio SmarTec GmbH\"\n" +
	"9.9.9.0\t9.9.9.255\t19281\tUS\tQUAD9-AS-1 - Quad9\n" +
	"146.66.155.0\t146.66.155.255\t32590\tUS\tVALVE-CORPORATION - Valve Corporation\n" +
	"172.16.0.0\t172.31.255.255\t0\tNone\tNot routed\n" +
	"223.255.254.0\t223.255.254.255\t55415\tSG\tMBS-SG - 4 Shenton Way\n"

func TestLookup(t *testing.T) {
	table, err := ParseASTable(strings.NewReader(asLines))
	if err != nil {
		t.Fatal(err)
	}

	cloudflare := AS{Number: 13335, Name: "CLOUDFLARENET - Cloudflare, Inc."}
	gtelecom := AS{Number: 38803, Name: "GTELECOM-AS-AP - Gtelecom Pty Ltd"}
	tot := AS{Number: 23969, Name: "TOT-NET - TOT Public Company Limited"}
	valve := AS{Number: 32590, Name: "VALVE-CORPORATION - Valve Corporation"}

	tests := []struct {
		name string
		ip   string
		want AS // the zero AS means that nobody owns the address
	}{
		{"middle of a range", "146.66.155.66", valve},
		{"first address of a range", "146.66.155.0", valve},
		{"last address of a range", "146.66.155.255", valve},
		{"first address of the table", "1.0.0.0", cloudflare},
		{"last address of the first range", "1.0.0.255", cloudflare},
		{"range right after an unrouted one", "1.0.4.0", gtelecom},
		{"last address of the table", "223.255.254.255", AS{55415, "MBS-SG - 4 Shenton Way"}},

		// This range is not a CIDR block, so it does not fit in one netip.Prefix.
		{"start of an uneven range", "1.0.136.0", tot},
		{"end of an uneven range", "1.0.180.255", tot},
		{"just after an uneven range", "1.0.181.0", AS{}},

		// As text, "9.9.9.9" comes after "146.66.155.66". As a number, it comes before.
		{"small first number", "9.9.9.9", AS{19281, "QUAD9-AS-1 - Quad9"}},

		// Quotes are plain characters here, and they do not always come in pairs.
		// The numbers also do not fit in 16 bits.
		{"quotes in the name", "2.27.57.1", AS{207513, `HOSTOFF LLC "HOSTOFF CSL"`}},
		{"unpaired quote in the name", "2.56.170.1", AS{213300, `accompio-smartec-AS accompio SmarTec GmbH"`}},

		{"not routed", "1.0.2.1", AS{}},
		{"private", "172.27.0.1", AS{}},
		{"gap just before a range", "146.66.154.255", AS{}},
		{"gap just after a range", "146.66.156.0", AS{}},
		{"before the table", "0.0.0.1", AS{}},
		{"after the table", "240.0.0.1", AS{}},
		{"IPv6", "2606:4700::1111", AS{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := table.Lookup(netip.MustParseAddr(tt.ip))
			if wantOK := tt.want != (AS{}); got != tt.want || ok != wantOK {
				t.Errorf("Lookup(%s) = %+v, %v, want %+v, %v", tt.ip, got, ok, tt.want, wantOK)
			}
		})
	}

	// A silent hop has no address at all.
	if got, ok := table.Lookup(netip.Addr{}); ok {
		t.Errorf("Lookup of the zero address = %+v, true, want false", got)
	}
}

func TestParseASTableRejectsBadLines(t *testing.T) {
	const first = "1.0.4.0\t1.0.7.255\t38803\tAU\tGTELECOM\n"

	tests := []struct {
		name string
		line string
	}{
		{"missing field", "9.9.9.0\t9.9.9.255\t19281\tUS"},
		{"extra field", "9.9.9.0\t9.9.9.255\t19281\tUS\tQUAD9\textra"},
		{"spaces instead of tabs", "9.9.9.0 9.9.9.255 19281 US QUAD9"},
		{"bad start", "9.9.9\t9.9.9.255\t19281\tUS\tQUAD9"},
		{"bad end", "9.9.9.0\t9.9.9.256\t19281\tUS\tQUAD9"},
		{"IPv6 range", "2606:4700::\t2606:4700::ffff\t13335\tUS\tCLOUDFLARENET"},
		{"AS number is not a number", "9.9.9.0\t9.9.9.255\tAS19281\tUS\tQUAD9"},
		{"negative AS number", "9.9.9.0\t9.9.9.255\t-1\tUS\tQUAD9"},
		{"AS number over 32 bits", "9.9.9.0\t9.9.9.255\t4294967296\tUS\tQUAD9"},
		{"end before start", "9.9.9.255\t9.9.9.0\t19281\tUS\tQUAD9"},
		{"not sorted", "1.0.0.0\t1.0.0.255\t13335\tUS\tCLOUDFLARENET"},
		{"overlaps the previous range", "1.0.7.255\t1.0.8.255\t13335\tUS\tCLOUDFLARENET"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseASTable(strings.NewReader(first + tt.line + "\n"))
			if err == nil {
				t.Fatalf("got no error for %q, want one", tt.line)
			}
			if !strings.Contains(err.Error(), "line 2") {
				t.Errorf("error %q does not say that line 2 is bad", err)
			}
		})
	}
}

func TestParseASTableRejectsEmptyTable(t *testing.T) {
	if _, err := ParseASTable(strings.NewReader("")); err == nil {
		t.Error("got no error for an empty table, want one")
	}
}

func TestParseASTableReadFails(t *testing.T) {
	// The connection can drop halfway. Half a table must not look like a full one.
	r := io.MultiReader(strings.NewReader(asLines), iotest.ErrReader(io.ErrUnexpectedEOF))
	if _, err := ParseASTable(r); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("got error %v, want it to wrap %v", err, io.ErrUnexpectedEOF)
	}
}
