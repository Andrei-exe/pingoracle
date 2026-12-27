// Command pingoracle finds out why a game is lagging.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Andrei-exe/pingoracle/internal/probe"
	"github.com/Andrei-exe/pingoracle/internal/steam"
)

const usage = `Usage: pingoracle <command>

Commands:
  relays   list the Valve relay locations used by CS2
  ping     ping the relay locations closest to you
`
const probeCount = 10

type pingRow struct {
	pop   string
	ip    netip.Addr
	stats probe.Stats
}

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
	var desiredPOPs []steam.POP
	popList := strings.Split(list, ",")
	seen := make(map[string]bool)
	for _, pop := range popList {
		code := strings.TrimSpace(pop)
		if seen[code] {
			continue
		}
		index := slices.IndexFunc(pops, func(a steam.POP) bool { return a.Code == code })
		if index == -1 {
			return nil, fmt.Errorf("unknown POP %q (see: pingoracle relays)", code)
		}
		desiredPOPs = append(desiredPOPs, pops[index])
		seen[code] = true
	}
	return desiredPOPs, nil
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
	fs := flag.NewFlagSet("ping", flag.ContinueOnError)
	list := fs.String("pop", "vie,waw,fra", "comma-separated POP codes")
	err := fs.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q (write POP codes without spaces: vie,waw)", fs.Arg(0))
	}

	pops, err := fetchPOPs(ctx)
	if err != nil {
		return err
	}

	selected, err := selectPOPs(pops, *list)
	if err != nil {
		return err
	}

	var rows []pingRow
	for _, p := range selected {
		for _, r := range p.Relays {
			rows = append(rows, pingRow{
				pop: p.Code,
				ip:  r.IP,
			})
		}
	}

	icmp, err := probe.NewICMP()
	if err != nil {
		return fmt.Errorf("new icmp probe: %w", err)
	}
	defer icmp.Close()

	for i := range rows {
		results, err := probe.Repeat(ctx, icmp, rows[i].ip, 2)
		if err != nil {
			return err
		}
		rows[i].stats = probe.Summarize(results)
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "POP\tIP\tLOSS\tMIN\tMAX\tAVG\tJITTER")
	for _, row := range rows {
		s := row.stats
		if s.Sent == 0 {
			continue
		}
		if s.Received == 0 {
			fmt.Fprintf(w, "%s\t%s\t%.1f%%\t-\t-\t-\t-\n", row.pop, row.ip, s.LossPct)
		} else {
			fmt.Fprintf(w, "%s\t%s\t%.1f%%\t%v\t%v\t%v\t%v\n", row.pop, row.ip, s.LossPct, s.Min, s.Max, s.Avg.Round(100*time.Microsecond), s.Jitter.Round(100*time.Microsecond))
		}
	}
	return w.Flush()
}
