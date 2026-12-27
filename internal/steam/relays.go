// Package steam reads the public list of Valve relays used by CS2.
package steam

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"slices"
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

type relayJSON struct {
	IPv4      netip.Addr `json:"ipv4"`
	PortRange [2]uint16  `json:"port_range"`
}

type popJSON struct {
	Desc   string      `json:"desc"`
	Relays []relayJSON `json:"relays"`
}

type configJSON struct {
	Success bool               `json:"success"`
	Pops    map[string]popJSON `json:"pops"`
}

// Parse decodes a GetSDRConfig response.
//
// It returns only POPs that have at least one relay, sorted by Code.
// It returns an error if the JSON is invalid, if "success" is not true, if a
// relay has no IP, or if no POP has any relays.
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
	var pops []POP
	var config configJSON
	if err := json.NewDecoder(r).Decode(&config); err != nil {
		return nil, fmt.Errorf("decode relay list: %w", err)
	}
	if !config.Success {
		return nil, errors.New("relay list: success is not true")
	}

	for code, pop := range config.Pops {
		if len(pop.Relays) == 0 {
			continue
		}
		var relays []Relay
		for _, rel := range pop.Relays {
			if !rel.IPv4.IsValid() {
				return nil, fmt.Errorf("missing ipv4 in pop %v", code)
			}
			relays = append(relays, Relay{
				IP:      rel.IPv4,
				PortMin: rel.PortRange[0],
				PortMax: rel.PortRange[1],
			})
		}
		pops = append(pops, POP{
			Code:   code,
			Desc:   pop.Desc,
			Relays: relays,
		})
	}
	if len(pops) == 0 {
		return nil, errors.New("relay list: no location has relays, the format may have changed")
	}
	slices.SortFunc(pops, func(a, b POP) int {
		return cmp.Compare(a.Code, b.Code)
	})
	return pops, nil
}

// Fetch downloads the relay list from url and parses it.
//
// Pass ConfigURL in real code. Tests pass the address of a local fake server.
// Any status other than 200 is an error.
func Fetch(ctx context.Context, client *http.Client, url string) ([]POP, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("create new request: %w", err)
	}

	response, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("send http request: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download relay list: %s", response.Status)
	}

	return Parse(response.Body)
}
