package probe

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// These tests also run inside synctest, so the waits take no real time.

var silent = Result{Status: StatusTimeout}

// router is the answer of a router on the way. Each n is a different router.
func router(n byte, ms int) Result {
	return Result{
		Status: StatusTTLExpired,
		From:   netip.AddrFrom4([4]byte{198, 51, 100, n}),
		RTT:    time.Duration(ms) * time.Millisecond,
	}
}

func arrived(ms int) Result {
	return Result{Status: StatusReply, From: target, RTT: time.Duration(ms) * time.Millisecond}
}

// hops numbers the results the way Trace should: the first one has TTL 1.
func hops(results ...Result) []Hop {
	var out []Hop
	for i, r := range results {
		out = append(out, Hop{TTL: uint8(i + 1), Result: r})
	}
	return out
}

type sentProbe struct {
	ttl        uint8
	start, end time.Time
}

// fakeRoute plays the part of the network. It also checks what must be true for
// every probe that Trace sends.
type fakeRoute struct {
	t    *testing.T
	sent []sentProbe

	// answer gets the TTL, and the number of the try at that TTL, starting from 0.
	answer func(ttl uint8, try int) (Result, error)
}

func (f *fakeRoute) Probe(dst netip.Addr, ttl uint8, timeout time.Duration) (Result, error) {
	f.t.Helper()
	if len(f.sent) >= maxHops*hopTries {
		f.t.Fatalf("already sent %d probes and still going: does the loop ever stop?", len(f.sent))
	}
	if dst != target {
		f.t.Errorf("dst = %v, want %v", dst, target)
	}
	if timeout <= 0 {
		f.t.Errorf("timeout = %v, want more than zero", timeout)
	}

	start := time.Now()
	if len(f.sent) == 0 {
		if ttl != 1 {
			f.t.Fatalf("the first probe has TTL %d, want 1", ttl)
		}
	} else {
		last := f.sent[len(f.sent)-1]
		switch ttl {
		case last.ttl:
			if gap := start.Sub(last.start); gap < Interval {
				f.t.Errorf("TTL %d: two tries started %v apart, want at least %v", ttl, gap, Interval)
			}
		case last.ttl + 1:
			if wait := start.Sub(last.end); wait != 0 {
				f.t.Errorf("waited %v between TTL %d and TTL %d, want no wait", wait, last.ttl, ttl)
			}
		default:
			f.t.Errorf("TTL went from %d to %d, want the same or one more", last.ttl, ttl)
		}
	}

	try := 0
	for _, s := range f.sent {
		if s.ttl == ttl {
			try++
		}
	}
	res, err := f.answer(ttl, try)
	if res.Status == StatusTimeout {
		// Seen on a real PC: Windows gave up after 560ms when asked for a second.
		time.Sleep(min(timeout, 560*time.Millisecond))
	} else {
		time.Sleep(res.RTT)
	}
	f.sent = append(f.sent, sentProbe{ttl: ttl, start: start, end: time.Now()})
	return res, err
}

func TestTrace(t *testing.T) {
	unreachable := router(2, 9)
	unreachable.Status = StatusError

	tests := []struct {
		name   string
		route  []Result // the answer at TTL 1, 2, 3...
		probes int
	}{
		{"every hop answers", []Result{router(1, 0), router(2, 5), arrived(20)}, 3},
		{"the destination is the first hop", []Result{arrived(1)}, 1},
		{
			// A real route to Vienna. The silent hops still forward traffic.
			"silent hops in the middle",
			[]Result{router(1, 0), router(2, 2), router(3, 2), router(4, 16), silent, silent, silent, arrived(28)},
			5 + 3*hopTries,
		},
		{"the first hop is silent", []Result{silent, router(2, 5), arrived(20)}, 2 + hopTries},
		{"an error ends the route", []Result{router(1, 1), unreachable}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := &fakeRoute{t: t, answer: func(ttl uint8, _ int) (Result, error) {
					if int(ttl) > len(tt.route) {
						t.Fatalf("sent a probe with TTL %d, but the route ends at TTL %d", ttl, len(tt.route))
					}
					return tt.route[ttl-1], nil
				}}

				got, err := Trace(t.Context(), p, target)
				if err != nil {
					t.Fatal(err)
				}
				if want := hops(tt.route...); !slices.Equal(got, want) {
					t.Errorf("\n got %+v\nwant %+v", got, want)
				}
				if len(p.sent) != tt.probes {
					t.Errorf("sent %d probes, want %d", len(p.sent), tt.probes)
				}
			})
		})
	}
}

func TestTraceRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// The second hop loses every try except the last one.
		p := &fakeRoute{t: t, answer: func(ttl uint8, try int) (Result, error) {
			switch {
			case ttl == 1:
				return router(1, 1), nil
			case ttl == 2 && try < hopTries-1:
				return silent, nil
			case ttl == 2:
				return router(2, 5), nil
			default:
				return arrived(20), nil
			}
		}}

		got, err := Trace(t.Context(), p, target)
		if err != nil {
			t.Fatalf("a lost probe must not be an error: %v", err)
		}
		if want := hops(router(1, 1), router(2, 5), arrived(20)); !slices.Equal(got, want) {
			t.Errorf("\n got %+v\nwant %+v", got, want)
		}
	})
}

func TestTraceGivesUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &fakeRoute{t: t, answer: func(uint8, int) (Result, error) {
			return silent, nil
		}}

		got, err := Trace(t.Context(), p, target)
		if err != nil {
			t.Fatalf("not reaching the destination must not be an error: %v", err)
		}
		if want := hops(slices.Repeat([]Result{silent}, maxHops)...); !slices.Equal(got, want) {
			t.Errorf("got %d hops, want %d silent ones\n%+v", len(got), maxHops, got)
		}
	})
}

func TestTraceCanceledWhileWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &fakeRoute{t: t, answer: func(ttl uint8, _ int) (Result, error) {
			if ttl == 1 {
				return router(1, 5), nil
			}
			return silent, nil
		}}

		// The first try at TTL 2 ends at 565ms. Ctrl+C comes during the wait after it.
		stopAt := 800 * time.Millisecond
		ctx, cancel := context.WithTimeout(t.Context(), stopAt)
		defer cancel()

		start := time.Now()
		got, err := Trace(ctx, p, target)
		if err != nil {
			t.Errorf("err = %v, want nil: stopping early is not an error", err)
		}
		if want := hops(router(1, 5)); !slices.Equal(got, want) {
			t.Errorf("the unfinished hop must be left out\n got %+v\nwant %+v", got, want)
		}
		if took := time.Since(start); took != stopAt {
			t.Errorf("returned after %v, want %v: it must not finish the wait first", took, stopAt)
		}
	})
}

func TestTraceCanceledBetweenHops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		// Every hop answers, so Trace never waits. It must notice Ctrl+C anyway.
		p := &fakeRoute{t: t, answer: func(ttl uint8, _ int) (Result, error) {
			if ttl == 3 {
				cancel()
			}
			return router(ttl, 5), nil
		}}

		if _, err := Trace(ctx, p, target); err != nil {
			t.Errorf("err = %v, want nil: stopping early is not an error", err)
		}
		if len(p.sent) != 3 {
			t.Errorf("sent %d probes, want 3: none after Ctrl+C", len(p.sent))
		}
	})
}

func TestTraceAlreadyCanceled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &fakeRoute{t: t, answer: func(uint8, int) (Result, error) {
			return arrived(20), nil
		}}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		got, err := Trace(ctx, p, target)
		if err != nil {
			t.Errorf("err = %v, want nil: stopping early is not an error", err)
		}
		if len(got) != 0 || len(p.sent) != 0 {
			t.Errorf("sent %d probes and got %d hops, want none", len(p.sent), len(got))
		}
	})
}

func TestTraceProbeFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		broken := errors.New("network is down")
		p := &fakeRoute{t: t, answer: func(ttl uint8, _ int) (Result, error) {
			if ttl == 3 {
				return Result{}, broken
			}
			return router(ttl, 5), nil
		}}

		got, err := Trace(t.Context(), p, target)
		if !errors.Is(err, broken) {
			t.Errorf("err = %v, want it to wrap %q", err, broken)
		}
		if want := hops(router(1, 5), router(2, 5)); !slices.Equal(got, want) {
			t.Errorf("\n got %+v\nwant %+v", got, want)
		}
		if len(p.sent) != 3 {
			t.Errorf("sent %d probes, want 3: stop at the first one that fails", len(p.sent))
		}
	})
}
