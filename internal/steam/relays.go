// Package steam reads the public list of Valve relays used by CS2.
package steam

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/netip"
)

// ConfigURL returns the relay list for CS2 (app 730). No API key is needed.
// The endpoint is public but not officially documented, so its format may change.
const ConfigURL = "https://api.steampowered.com/ISteamApps/GetSDRConfig/v1/?appid=730"

// POP is a Valve point of presence: one location with one or more relays.
type POP struct {
	Code   string // short name, e.g. "vie"
	Desc   string // readable name, e.g. "Vienna (Austria)"
	Relays []Relay
}

// Relay is a single machine that carries game traffic.
type Relay struct {
	IP      netip.Addr
	PortMin uint16
	PortMax uint16
}

// Parse decodes a GetSDRConfig response.
//
// It returns only POPs that have at least one relay, sorted by Code.
// It returns an error if the JSON is invalid or if "success" is not true.
//
// The response looks like this (see testdata/sdrconfig.json for a real sample):
//
//	{
//	  "success": true,
//	  "pops": {
//	    "vie": {
//	      "desc": "Vienna (Austria)",
//	      "relays": [{"ipv4": "146.66.155.66", "port_range": [27015, 27060]}]
//	    }
//	  }
//	}
func Parse(r io.Reader) ([]POP, error) {
	// TODO(andrei): ROADMAP 0.1
	//
	// Hints:
	//   - Define small unexported structs with `json:"..."` tags that mirror the
	//     response, decode into them, then convert to []POP.
	//   - "pops" is a JSON object with changing keys, so it maps to a Go map.
	//   - Go randomizes map iteration order. That is why the result must be sorted.
	//   - netip.Addr can be decoded straight from a JSON string.
	return nil, errors.New("steam.Parse: not implemented yet (ROADMAP 0.1)")
}

// Fetch downloads the relay list from url and parses it.
//
// Pass ConfigURL in real code. Tests pass the address of a local fake server.
// Any status other than 200 is an error.
func Fetch(ctx context.Context, client *http.Client, url string) ([]POP, error) {
	// TODO(andrei): ROADMAP 0.2
	//
	// Hints:
	//   - http.NewRequestWithContext, then client.Do.
	//   - Close the body with defer, but only after checking the error.
	//   - Wrap errors with fmt.Errorf("...: %w", err) so the cause is not lost.
	return nil, errors.New("steam.Fetch: not implemented yet (ROADMAP 0.2)")
}
