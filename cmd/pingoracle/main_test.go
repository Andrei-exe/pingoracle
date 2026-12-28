package main

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Andrei-exe/pingoracle/internal/probe"
	"github.com/Andrei-exe/pingoracle/internal/steam"
)

func TestPrintHops(t *testing.T) {
	addr := netip.MustParseAddr
	hops := []probe.Hop{
		{TTL: 1, Result: probe.Result{Status: probe.StatusTTLExpired, From: addr("192.168.1.1")}},
		{TTL: 2, Result: probe.Result{Status: probe.StatusTTLExpired, From: addr("198.51.100.2"), RTT: 16 * time.Millisecond}},
		{TTL: 3, Result: probe.Result{Status: probe.StatusTimeout}},
		{TTL: 4, Result: probe.Result{Status: probe.StatusReply, From: addr("192.0.2.7"), RTT: 28 * time.Millisecond}},
		{TTL: 5, Result: probe.Result{Status: probe.StatusError, From: addr("198.51.100.5"), RTT: 9 * time.Millisecond}},
	}
	want := [][]string{
		{"HOP", "IP", "PING"},
		{"1", "192.168.1.1", "<1ms"},
		{"2", "198.51.100.2", "16ms"},
		{"3", "*", "*"},
		{"4", "192.0.2.7", "28ms"},
		{"5", "198.51.100.5", "error"},
	}

	var out strings.Builder
	if err := printHops(&out, hops); err != nil {
		t.Fatal(err)
	}
	// Compare the cells, not the spaces between them.
	var got [][]string
	for line := range strings.Lines(out.String()) {
		got = append(got, strings.Fields(line))
	}
	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("got:\n%s\nwant these cells: %q", out.String(), want)
	}
}

func TestSelectPOPs(t *testing.T) {
	pops := []steam.POP{{Code: "ams"}, {Code: "fra"}, {Code: "vie"}, {Code: "waw"}}

	tests := []struct {
		name string
		list string
		want []string
	}{
		{"one", "vie", []string{"vie"}},
		{"keeps the order of the list", "vie,waw,fra", []string{"vie", "waw", "fra"}},
		{"spaces around codes", " vie, waw ", []string{"vie", "waw"}},
		// Otherwise its relays would get two probes per second.
		{"a repeated code counts once", "vie,waw,vie", []string{"vie", "waw"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			selected, err := selectPOPs(pops, tt.list)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, p := range selected {
				got = append(got, p.Code)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSelectPOPsErrors(t *testing.T) {
	pops := []steam.POP{{Code: "vie"}, {Code: "waw"}}

	t.Run("unknown code", func(t *testing.T) {
		_, err := selectPOPs(pops, "vie,xyz")
		if err == nil {
			t.Fatal("got no error, want one")
		}
		if !strings.Contains(err.Error(), "xyz") {
			t.Errorf("err = %q, want it to name the unknown code xyz", err)
		}
	})
	t.Run("empty list", func(t *testing.T) {
		if _, err := selectPOPs(pops, ""); err == nil {
			t.Error("got no error, want one")
		}
	})
}
