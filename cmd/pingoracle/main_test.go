package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/Andrei-exe/pingoracle/internal/steam"
)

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
