// Command pingoracle finds out why a game is lagging.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/Andrei-exe/pingoracle/internal/probe"
	"github.com/Andrei-exe/pingoracle/internal/steam"
)

const usage = `Usage: pingoracle <command>

Commands:
  relays   list the Valve relay locations used by CS2
  ping     ping the relay locations closest to you
  trace    show every hop on the way to a relay
  watch    measure every hop on the way to a relay until you press Ctrl+C
`
const probeCount = 10

type pingRow struct {
	pop   string
	ip    netip.Addr
	stats probe.Stats
	err   error
}

func durationOrLessThanMS(duration time.Duration) string {
	if duration < time.Millisecond {
		return "<1ms"
	}
	return duration.Round(100 * time.Microsecond).String()
}

func main() {
	// Ctrl+C cancels ctx, so long-running commands can stop cleanly.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// ErrHelp only means that the user asked for help with -h.
	if err := run(ctx, os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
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
	case "trace":
		return runTrace(ctx, args[1:])
	case "watch":
		return runWatch(ctx, args[1:])
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	default:
		return fmt.Errorf("unknown command %q\n\n%s", args[0], usage)
	}
}

// parseFlags parses args and refuses anything left over after the flags. Otherwise a
// typo like "-pop vie, waw" would silently ignore waw.
//
// For -h it returns flag.ErrHelp, like fs.Parse does, so that the command stops too.
// main knows that this is not a failure.
func parseFlags(fs *flag.FlagSet, args []string) error {
	err := fs.Parse(args)
	if err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q (use -pop and write POP codes without spaces)", fs.Arg(0))
	}
	return nil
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

// selectPOP returns the one POP named by code. It follows the same rules as selectPOPs,
// but more than one location is an error.
func selectPOP(pops []steam.POP, code string) (steam.POP, error) {
	desiredPOPs, err := selectPOPs(pops, code)
	if err != nil {
		return steam.POP{}, err
	}
	if len(desiredPOPs) > 1 {
		return steam.POP{}, fmt.Errorf("only one location is accepted, got %q", code)
	}
	return desiredPOPs[0], nil
}

func runPing(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("ping", flag.ContinueOnError)
	list := fs.String("pop", "vie,waw,fra", "comma-separated POP codes")
	err := parseFlags(fs, args)
	if err != nil {
		return err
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

	var wg sync.WaitGroup
	for i := range rows {
		wg.Go(func() {
			results, err := probe.Repeat(ctx, icmp, rows[i].ip, probeCount)
			rows[i].stats = probe.Summarize(results, probe.StatusReply)
			rows[i].err = err
		})
	}
	wg.Wait()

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
	if flushErr := w.Flush(); flushErr != nil {
		return flushErr
	}
	for _, row := range rows {
		if row.err != nil {
			return row.err
		}
	}
	return nil
}

func runTrace(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("trace", flag.ContinueOnError)
	selectedPop := fs.String("pop", "vie", "single POP code")
	err := parseFlags(fs, args)
	if err != nil {
		return err
	}

	pops, err := fetchPOPs(ctx)
	if err != nil {
		return err
	}

	desiredPop, err := selectPOP(pops, *selectedPop)
	if err != nil {
		return err
	}

	relay := desiredPop.Relays[0]
	icmp, err := probe.NewICMP()
	if err != nil {
		return err
	}
	defer icmp.Close()

	fmt.Printf("Tracing the route to %s (%s)\n", relay.IP, desiredPop.Desc)
	hops, traceErr := probe.Trace(ctx, icmp, relay.IP)
	printErr := printHops(os.Stdout, hops)
	if printErr != nil {
		return printErr
	}
	if traceErr != nil {
		return traceErr
	}
	if ctx.Err() != nil {
		return nil
	}
	if hops[len(hops)-1].Result.Status != probe.StatusReply {
		fmt.Println("relay didn't answer")
	}

	return nil
}

// printHops writes a table with the columns HOP, IP and PING.
//
// A silent hop shows "*" as its IP and as its ping. A ping of zero shows "<1ms",
// because Windows only counts whole milliseconds. A hop that answered with an error
// shows its IP, and "error" as its ping.
func printHops(out io.Writer, hops []probe.Hop) error {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "HOP\tIP\tPING")
	for _, hop := range hops {
		ip := hop.Result.From.String()
		ping := hop.Result.RTT.String()
		switch {
		case hop.Result.Status == probe.StatusTimeout:
			ip = "*"
			ping = "*"
		case hop.Result.Status == probe.StatusError:
			ping = "error"
		case hop.Result.RTT == 0:
			ping = "<1ms"
		}
		fmt.Fprintf(w, "%d\t%s\t%s\n", hop.TTL, ip, ping)
	}
	return w.Flush()
}

func runWatch(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("watch", flag.ContinueOnError)
	selectedPop := fs.String("pop", "vie", "single POP code")
	duration := fs.Duration("for", 0, "how long to run watch for, like 30s or 10m (default: until ctrl+c)")
	err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if *duration < 0 {
		return fmt.Errorf("-for must be positive, got %v", *duration)
	}

	pops, err := fetchPOPs(ctx)
	if err != nil {
		return err
	}

	desiredPop, err := selectPOP(pops, *selectedPop)
	if err != nil {
		return err
	}

	relay := desiredPop.Relays[0]
	icmp, err := probe.NewICMP()
	if err != nil {
		return err
	}
	defer icmp.Close()

	fmt.Printf("Tracing the route to %s (%s)\n", relay.IP, desiredPop.Desc)
	hops, traceErr := probe.Trace(ctx, icmp, relay.IP)
	if traceErr != nil {
		return traceErr
	}
	if ctx.Err() != nil {
		return nil
	}
	if hops[len(hops)-1].Result.Status != probe.StatusReply {
		return errors.New("relay did not answer")
	}

	if *duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *duration)
		defer cancel()
		fmt.Printf("Measurements for %s relay started, stop with Ctrl+C (will run for %v)\n", desiredPop.Desc, *duration)
	} else {
		fmt.Printf("Measurements for %s relay started, stop with Ctrl+C\n", desiredPop.Desc)
	}
	results := probe.Watch(ctx, icmp, relay.IP, len(hops))
	stats := probe.SummarizeHops(results)
	printErr := printStats(os.Stdout, hops, stats)
	if printErr != nil {
		return printErr
	}
	fmt.Println("Loss at a middle hop matters only if every hop after it has loss too")

	return nil
}

// printStats writes a table with one row for each hop. hops[i] and stats[i] belong to the
// same hop. The columns are HOP, IP, SENT, UNSENT, LOSS, MIN, MAX, AVG and JITTER.
//
// A hop that was silent during the trace shows "*" as its IP. LOSS is "-" when nothing was
// sent, because 0% would look like a good result. MIN, MAX, AVG and JITTER are "-" when
// nothing came back. A MIN, MAX or AVG under a millisecond shows "<1ms". AVG and JITTER
// are rounded to 0.1ms, like in the ping command.
func printStats(out io.Writer, hops []probe.Hop, stats []probe.Stats) error {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "HOP\tIP\tSENT\tUNSENT\tLOSS\tMIN\tMAX\tAVG\tJITTER")
	for i := range stats {
		ip := hops[i].Result.From.String()
		minPing := durationOrLessThanMS(stats[i].Min)
		maxPing := durationOrLessThanMS(stats[i].Max)
		avgPing := durationOrLessThanMS(stats[i].Avg)
		jitter := stats[i].Jitter.Round(100 * time.Microsecond).String()
		if stats[i].Received == 0 {
			minPing = "-"
			maxPing = "-"
			avgPing = "-"
			jitter = "-"
		}
		if hops[i].Result.Status == probe.StatusTimeout {
			ip = "*"
		}
		if stats[i].Sent == 0 {
			fmt.Fprintf(w, "%d\t%s\t%d\t%d\t-\t%s\t%s\t%s\t%s\n", hops[i].TTL, ip, stats[i].Sent, stats[i].NotSent, minPing, maxPing, avgPing, jitter)
		} else {
			fmt.Fprintf(w, "%d\t%s\t%d\t%d\t%.1f%%\t%s\t%s\t%s\t%s\n", hops[i].TTL, ip, stats[i].Sent, stats[i].NotSent, stats[i].LossPct, minPing, maxPing, avgPing, jitter)
		}
	}
	return w.Flush()
}
