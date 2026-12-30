package main

import (
	"errors"
	"flag"
	"io"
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

func TestPrintStats(t *testing.T) {
	addr := netip.MustParseAddr
	ms, us := time.Millisecond, time.Microsecond
	hops := []probe.Hop{
		{TTL: 1, Result: probe.Result{Status: probe.StatusTTLExpired, From: addr("192.168.1.1")}},
		{TTL: 2, Result: probe.Result{Status: probe.StatusTTLExpired, From: addr("198.51.100.2"), RTT: 16 * ms}},
		{TTL: 3, Result: probe.Result{Status: probe.StatusTimeout}},
		{TTL: 4, Result: probe.Result{Status: probe.StatusTTLExpired, From: addr("198.51.100.4"), RTT: 20 * ms}},
		{TTL: 5, Result: probe.Result{Status: probe.StatusReply, From: addr("192.0.2.7"), RTT: 28 * ms}},
	}
	stats := []probe.Stats{
		{Sent: 600, Received: 600, Max: 3 * ms, Avg: 400 * us, Jitter: 512 * us},
		{Sent: 600, Received: 360, LossPct: 40, Min: 16 * ms, Max: 21 * ms, Avg: 16040 * us, Jitter: 1260 * us},
		{Sent: 600, LossPct: 100},
		{NotSent: 600},
		{Sent: 590, NotSent: 10, Received: 590, Min: 28 * ms, Max: 35 * ms, Avg: 28512 * us, Jitter: 731 * us},
	}
	want := [][]string{
		{"HOP", "IP", "SENT", "UNSENT", "LOSS", "MIN", "MAX", "AVG", "JITTER"},
		{"1", "192.168.1.1", "600", "0", "0.0%", "<1ms", "3ms", "<1ms", "500µs"},
		{"2", "198.51.100.2", "600", "0", "40.0%", "16ms", "21ms", "16ms", "1.3ms"},
		{"3", "*", "600", "0", "100.0%", "-", "-", "-", "-"},
		{"4", "198.51.100.4", "0", "600", "-", "-", "-", "-", "-"},
		{"5", "192.0.2.7", "590", "10", "0.0%", "28ms", "35ms", "28.5ms", "700µs"},
	}

	var out strings.Builder
	if err := printStats(&out, hops, stats); err != nil {
		t.Fatal(err)
	}
	// Compare the cells, not the spaces between them.
	var got [][]string
	for line := range strings.Lines(out.String()) {
		got = append(got, strings.Fields(line))
	}
	if len(got) != len(want) {
		t.Fatalf("got %d lines, want %d:\n%s", len(got), len(want), out.String())
	}
	for i := range want {
		if !slices.Equal(got[i], want[i]) {
			t.Errorf("line %d\n got %q\nwant %q", i, got[i], want[i])
		}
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

func TestSelectPOP(t *testing.T) {
	pops := []steam.POP{{Code: "fra"}, {Code: "vie"}, {Code: "waw"}}

	for _, code := range []string{"vie", " vie ", "vie,vie"} {
		got, err := selectPOP(pops, code)
		if err != nil {
			t.Errorf("selectPOP(%q): %v", code, err)
		} else if got.Code != "vie" {
			t.Errorf("selectPOP(%q) = %q, want vie", code, got.Code)
		}
	}

	// want is what the user must see in the message to understand the mistake.
	for _, tt := range []struct{ code, want string }{
		{"vie,waw", "vie,waw"},
		{"xyz", "xyz"},
		{"", "unknown"},
	} {
		_, err := selectPOP(pops, tt.code)
		if err == nil {
			t.Errorf("selectPOP(%q): got no error, want one", tt.code)
		} else if !strings.Contains(err.Error(), tt.want) {
			t.Errorf("selectPOP(%q): err = %q, want it to mention %q", tt.code, err, tt.want)
		}
	}
}

func TestParseFlags(t *testing.T) {
	// parse returns the value of -pop after parseFlags.
	parse := func(args ...string) (string, error) {
		fs := flag.NewFlagSet("test", flag.ContinueOnError)
		fs.SetOutput(io.Discard) // the usage text is noise here
		pop := fs.String("pop", "vie", "")
		err := parseFlags(fs, args)
		return *pop, err
	}

	t.Run("a flag", func(t *testing.T) {
		if got, err := parse("-pop", "waw"); err != nil || got != "waw" {
			t.Errorf("got %q and err %v, want waw and no error", got, err)
		}
	})
	t.Run("no flags", func(t *testing.T) {
		if got, err := parse(); err != nil || got != "vie" {
			t.Errorf("got %q and err %v, want the default vie and no error", got, err)
		}
	})
	t.Run("help", func(t *testing.T) {
		if _, err := parse("-h"); !errors.Is(err, flag.ErrHelp) {
			t.Errorf("err = %v, want flag.ErrHelp: with nil, the command would start measuring", err)
		}
	})
	t.Run("unknown flag", func(t *testing.T) {
		if _, err := parse("-nope"); err == nil || !strings.Contains(err.Error(), "nope") {
			t.Errorf("err = %v, want one that names the flag", err)
		}
	})
	t.Run("something left over", func(t *testing.T) {
		if _, err := parse("-pop", "vie,", "waw"); err == nil || !strings.Contains(err.Error(), "waw") {
			t.Errorf("err = %v, want one that names the extra argument waw", err)
		}
	})
}
