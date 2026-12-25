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
	if _, err := Parse(strings.NewReader(`{"success": true, "pops": {}}`)); err != nil {
		t.Fatalf("valid empty response: %v", err)
	}

	for name, body := range map[string]string{
		"not json":         `<html>Service Unavailable</html>`,
		"success is false": `{"success": false}`,
		"success missing":  `{"pops": {}}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse(strings.NewReader(body)); err == nil {
				t.Error("got no error, want one")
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

func TestFetchBadStatus(t *testing.T) {
	// The body is valid on purpose: only the status code says something is wrong.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(`{"success": true, "pops": {}}`))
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
