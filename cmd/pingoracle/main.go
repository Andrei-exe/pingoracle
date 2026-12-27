// Command pingoracle finds out why a game is lagging.
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"text/tabwriter"
	"time"

	"github.com/Andrei-exe/pingoracle/internal/steam"
)

const usage = `Usage: pingoracle <command>

Commands:
  relays   list the Valve relay locations used by CS2
  ping     ping the relay locations closest to you
`

func main() {
	// Ctrl+C cancels ctx, so long-running commands can stop cleanly.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "pingoracle:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		fmt.Print(usage)
		return nil
	}
	switch args[0] {
	case "relays":
		return runRelays(ctx)
	case "ping":
		return runPing(ctx, args[1:])
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	default:
		return fmt.Errorf("unknown command %q\n\n%s", args[0], usage)
	}
}

func fetchPOPs(ctx context.Context) ([]steam.POP, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	return steam.Fetch(ctx, client, steam.ConfigURL)
}

func runRelays(ctx context.Context) error {
	pops, err := fetchPOPs(ctx)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "POP\tLOCATION\tRELAYS")
	for _, p := range pops {
		fmt.Fprintf(w, "%s\t%s\t%d\n", p.Code, p.Desc, len(p.Relays))
	}
	return w.Flush()
}

// selectPOPs returns the POPs named in list, which looks like "vie,waw,fra". It
// keeps the order of the list. A repeated code counts once, and spaces around a
// code are fine. A code that is not in pops is an error.
func selectPOPs(pops []steam.POP, list string) ([]steam.POP, error) {
	// TODO(andrei): ROADMAP 0.5
	return nil, errors.New("selectPOPs: not implemented yet (ROADMAP 0.5)")
}

func runPing(ctx context.Context, args []string) error {
	// TODO(andrei): ROADMAP 0.5
	//
	// Goal: a table with one row per relay: POP, IP, loss, min/avg/max, jitter.
	//
	// Steps:
	//   1. Read a -pop flag with flag.NewFlagSet. Default: "vie,waw,fra".
	//   2. fetchPOPs, then selectPOPs.
	//   3. probe.NewICMP, with a deferred Close.
	//   4. probe.Repeat, with 10 probes for each relay.
	//   5. probe.Summarize, then print the table like runRelays does.
	//
	// Do it one relay at a time first. Once that works, use one goroutine per relay.
	return errors.New("ping: not implemented yet (ROADMAP 0.5)")
}
