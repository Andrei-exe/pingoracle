package probe

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// These tests also run inside synctest, so ten minutes of watching take no real time.

// fakeHops plays the part of the network for Watch, which probes every hop at the same
// time. It also checks what must be true for every probe that Watch sends.
type fakeHops struct {
	t    *testing.T
	hops int

	// answer gets the TTL, and the number of the probe at that TTL, starting from 0.
	answer func(ttl uint8, n int) (Result, error)

	mu      sync.Mutex // guards the fields below: many goroutines call Probe
	starts  map[uint8][]time.Time
	running int
}

// fail reports a broken rule and ends the goroutine that broke it. Otherwise a loop
// that never stops would hang the test. The docs want Fatalf only in the test goroutine,
// because elsewhere it does not end the test. Ending just this goroutine is enough here.
func (f *fakeHops) fail(format string, args ...any) {
	f.t.Helper()
	f.t.Fatalf(format, args...)
}

// begin checks and records the start of a probe. It returns its number at that TTL.
func (f *fakeHops) begin(ttl uint8) int {
	f.t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()

	now := time.Now()
	n := len(f.starts[ttl])
	if n > 0 {
		if gap := now.Sub(f.starts[ttl][n-1]); gap < Interval {
			f.fail("TTL %d: probe %d started %v after the one before it, want at least %v", ttl, n, gap, Interval)
		}
	}
	if n >= 1000 {
		f.fail("TTL %d: already sent %d probes and still going: does the loop stop when ctx is done?", ttl, n)
	}
	if f.starts == nil {
		f.starts = make(map[uint8][]time.Time)
	}
	f.starts[ttl] = append(f.starts[ttl], now)
	f.running++
	return n
}

func (f *fakeHops) Probe(dst netip.Addr, ttl uint8, timeout time.Duration) (Result, error) {
	f.t.Helper()
	if dst != target {
		f.fail("dst = %v, want %v: probe the destination, only the TTL changes", dst, target)
	}
	if ttl < 1 || int(ttl) > f.hops {
		f.fail("ttl = %d, want 1 to %d", ttl, f.hops)
	}
	if timeout <= 0 || timeout > Interval {
		f.fail("timeout = %v, want more than zero and at most %v", timeout, Interval)
	}

	n := f.begin(ttl)
	res, err := f.answer(ttl, n)
	if res.Status == StatusTimeout {
		// A real timeout can end a bit late, so the probe takes longer than Interval.
		time.Sleep(timeout + 15*time.Millisecond)
	} else {
		time.Sleep(res.RTT)
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.running--
	return res, err
}

func checkResults(t *testing.T, got, want [][]Result) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got results for %d hops, want %d", len(got), len(want))
	}
	for i := range want {
		if !slices.Equal(got[i], want[i]) {
			t.Errorf("TTL %d\n got %+v\nwant %+v", i+1, got[i], want[i])
		}
	}
}

func TestWatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		want := [][]Result{
			{router(1, 1), router(1, 2), router(1, 1), router(1, 3)},
			{router(2, 9), router(2, 8), router(2, 7), router(2, 9)},
			{arrived(30), arrived(31), arrived(32), arrived(33)},
		}
		p := &fakeHops{t: t, hops: len(want), answer: func(ttl uint8, n int) (Result, error) {
			return want[ttl-1][n%4], nil
		}}

		// Probes start at 0s, 1s, 2s and 3s. Ctrl+C comes at 3.5s, during the wait.
		stopAt := 3500 * time.Millisecond
		ctx, cancel := context.WithTimeout(t.Context(), stopAt)
		defer cancel()

		start := time.Now()
		got := Watch(ctx, p, target, len(want))
		took := time.Since(start)

		checkResults(t, got, want)
		if took != stopAt {
			t.Errorf("returned after %v, want %v: it must not finish the wait first", took, stopAt)
		}
		for ttl, starts := range p.starts {
			for n, s := range starts {
				if at, want := s.Sub(start), time.Duration(n)*Interval; at != want {
					t.Errorf("TTL %d: probe %d started at %v, want %v", ttl, n, at, want)
				}
			}
		}
	})
}

// A silent hop blocks for the whole timeout, every time. The others must not notice.
func TestWatchSilentHop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		route := []Result{router(1, 1), silent, arrived(20)}
		p := &fakeHops{t: t, hops: len(route), answer: func(ttl uint8, _ int) (Result, error) {
			return route[ttl-1], nil
		}}

		ctx, cancel := context.WithTimeout(t.Context(), 5500*time.Millisecond)
		defer cancel()

		var want [][]Result
		for _, r := range route {
			want = append(want, slices.Repeat([]Result{r}, 6))
		}
		checkResults(t, Watch(ctx, p, target, len(route)), want)
	})
}

// Every second probe is lost and ends a bit late. fakeHops checks that the one after the
// next is not sent too early to catch up.
func TestWatchLostProbes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &fakeHops{t: t, hops: 1, answer: func(_ uint8, n int) (Result, error) {
			if n%2 == 0 {
				return silent, nil
			}
			return arrived(20), nil
		}}

		ctx, cancel := context.WithTimeout(t.Context(), 5500*time.Millisecond)
		defer cancel()

		want := [][]Result{{silent, arrived(20), silent, arrived(20), silent, arrived(20)}}
		checkResults(t, Watch(ctx, p, target, 1), want)
	})
}

// The Wi-Fi drops for two seconds and comes back.
func TestWatchNotSent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &fakeHops{t: t, hops: 2, answer: func(ttl uint8, n int) (Result, error) {
			if n == 2 || n == 3 {
				return Result{}, errors.New("network is down")
			}
			return router(ttl, 5), nil
		}}

		ctx, cancel := context.WithTimeout(t.Context(), 5500*time.Millisecond)
		defer cancel()

		notSent := Result{Status: StatusNotSent}
		var want [][]Result
		for ttl := range byte(2) {
			ok := router(ttl+1, 5)
			want = append(want, []Result{ok, ok, notSent, notSent, ok, ok})
		}
		checkResults(t, Watch(ctx, p, target, 2), want)
	})
}

func TestWatchCanceledDuringProbe(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		route := []Result{router(1, 5), arrived(500)}
		p := &fakeHops{t: t, hops: len(route), answer: func(ttl uint8, _ int) (Result, error) {
			return route[ttl-1], nil
		}}

		// The third probe to the destination runs from 2s to 2.5s. Ctrl+C comes at 2.2s.
		ctx, cancel := context.WithTimeout(t.Context(), 2200*time.Millisecond)
		defer cancel()

		start := time.Now()
		got := Watch(ctx, p, target, len(route))
		took := time.Since(start)

		p.mu.Lock()
		running := p.running
		p.mu.Unlock()
		if running != 0 {
			t.Fatalf("returned while %d probes were still running", running)
		}
		checkResults(t, got, [][]Result{
			slices.Repeat([]Result{route[0]}, 3),
			slices.Repeat([]Result{route[1]}, 3),
		})
		if want := 2500 * time.Millisecond; took != want {
			t.Errorf("returned after %v, want %v: right after the last probe ends", took, want)
		}
	})
}

func TestWatchAlreadyCanceled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &fakeHops{t: t, hops: 3, answer: func(ttl uint8, _ int) (Result, error) {
			return router(ttl, 5), nil
		}}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		checkResults(t, Watch(ctx, p, target, 3), make([][]Result, 3))
		if len(p.starts) != 0 {
			t.Errorf("sent probes to %d hops, want none", len(p.starts))
		}
	})
}

// Small delays add up. After ten minutes, every hop must still have the same number of
// probes, even though their pings are very different.
func TestWatchTenMinutes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const hops = 12
		p := &fakeHops{t: t, hops: hops, answer: func(ttl uint8, _ int) (Result, error) {
			return router(ttl, 10*int(ttl)), nil
		}}

		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute-Interval/2)
		defer cancel()

		got := Watch(ctx, p, target, hops)
		if len(got) != hops {
			t.Fatalf("got results for %d hops, want %d", len(got), hops)
		}
		for i, results := range got {
			if len(results) != 600 {
				t.Errorf("TTL %d: got %d results in ten minutes, want 600", i+1, len(results))
			}
		}
	})
}
