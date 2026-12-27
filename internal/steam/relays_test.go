package steam

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"
)

// validBody is the smallest response that Parse accepts: one POP with one relay.
const validBody = `{"success": true, "pops": {"vie": {"relays": [{"ipv4": "146.66.155.66", "port_range": [27015, 27060]}]}}}`

func TestParse(t *testing.T) {
	f, err := os.Open("testdata/sdrconfig.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	pops, err := Parse(f)
	if err != nil {
		t.Fatal(err)
	}

	// "fsn" is in the sample but has no relays, so it must be skipped.
	var codes []string
	for _, p := range pops {
		codes = append(codes, p.Code)
	}
	if got, want := strings.Join(codes, ","), "dfra,fra,vie,waw"; got != want {
		t.Fatalf("POP codes = %q, want %q", got, want)
	}

	vie := pops[2]
	if vie.Desc != "Vienna (Austria)" {
		t.Errorf("Desc = %q, want %q", vie.Desc, "Vienna (Austria)")
	}
	if len(vie.Relays) != 2 {
		t.Fatalf("got %d relays for vie, want 2", len(vie.Relays))
	}
	want := Relay{IP: netip.MustParseAddr("146.66.155.66"), PortMin: 27015, PortMax: 27060}
	if vie.Relays[0] != want {
		t.Errorf("first relay = %+v, want %+v", vie.Relays[0], want)
	}
}

func TestParseRejectsBadInput(t *testing.T) {
	// Make sure good input works first. Otherwise a stub that always fails would pass.
	if _, err := Parse(strings.NewReader(validBody)); err != nil {
		t.Fatalf("valid response: %v", err)
	}

	// Each JSON body has only one thing wrong, so no other check can catch it first.
	for name, body := range map[string]string{
		"not json":         `<html>Service Unavailable</html>`,
		"success is false": `{"success": false, "pops": {"vie": {"relays": [{"ipv4": "146.66.155.66", "port_range": [27015, 27060]}]}}}`,
		"success missing":  `{"pops": {"vie": {"relays": [{"ipv4": "146.66.155.66", "port_range": [27015, 27060]}]}}}`,
		"pops empty":       `{"success": true, "pops": {}}`,
		"pops renamed":     `{"success": true, "locations": {"vie": {"relays": [{"ipv4": "146.66.155.66", "port_range": [27015, 27060]}]}}}`,
		"relays renamed in every pop": `{"success": true, "pops": {
			"vie": {"servers": [{"ipv4": "146.66.155.66", "port_range": [27015, 27060]}]},
			"waw": {"servers": [{"ipv4": "155.133.230.98", "port_range": [27015, 27060]}]}
		}}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse(strings.NewReader(body)); err == nil {
				t.Error("got no error, want one")
			}
		})
	}
}

// The endpoint is not documented, so a field may be renamed one day.
// The JSON decoder does not complain about that. It leaves the IP empty.
func TestParseRejectsRelayWithoutIP(t *testing.T) {
	for name, relay := range map[string]string{
		"ipv4 renamed": `{"ip": "146.66.155.66", "port_range": [27015, 27060]}`,
		"ipv4 empty":   `{"ipv4": "", "port_range": [27015, 27060]}`,
	} {
		t.Run(name, func(t *testing.T) {
			body := `{"success": true, "pops": {"vie": {"desc": "Vienna (Austria)", "relays": [` + relay + `]}}}`
			pops, err := Parse(strings.NewReader(body))
			if err == nil {
				t.Fatalf("got %+v and no error, want an error", pops)
			}
			if !strings.Contains(err.Error(), "vie") {
				t.Errorf("error %q should mention the POP code vie", err)
			}
		})
	}
}

func TestFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "testdata/sdrconfig.json")
	}))
	defer srv.Close()

	pops, err := Fetch(context.Background(), srv.Client(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(pops) != 4 {
		t.Errorf("got %d POPs, want 4", len(pops))
	}

	t.Run("canceled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := Fetch(ctx, srv.Client(), srv.URL); !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want it to wrap context.Canceled", err)
		}
	})
}

func TestFetchBadURL(t *testing.T) {
	// No request can be built from this URL, so nothing is sent.
	if _, err := Fetch(context.Background(), http.DefaultClient, "://no-scheme"); err == nil {
		t.Error("got no error for a broken URL, want one")
	}
}

func TestFetchBadStatus(t *testing.T) {
	// The body is valid on purpose: only the status code says something is wrong.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(validBody))
	}))
	defer srv.Close()

	_, err := Fetch(context.Background(), srv.Client(), srv.URL)
	if err == nil {
		t.Fatal("got no error for status 503, want one")
	}
	if !strings.Contains(err.Error(), "503") {
		t.Errorf("error %q should mention the status code 503", err)
	}
}
