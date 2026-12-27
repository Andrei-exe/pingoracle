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

// These tests run inside synctest, where the clock is fake: a one second wait takes
// no real time, and time.Since gives exact values.

var target = netip.MustParseAddr("192.0.2.7")

// fakeProber answers from a function instead of the network. It also checks what
// must be true for every probe that Repeat sends.
type fakeProber struct {
	t      *testing.T
	starts []time.Time

	// answer gets the number of the probe, starting from 0.
	answer func(n int, timeout time.Duration) (Result, error)
}

func (f *fakeProber) Probe(dst netip.Addr, ttl uint8, timeout time.Duration) (Result, error) {
	f.t.Helper()
	if dst != target {
		f.t.Errorf("dst = %v, want %v", dst, target)
	}
	if ttl != MaxTTL {
		f.t.Errorf("ttl = %d, want MaxTTL (%d)", ttl, MaxTTL)
	}
	if timeout <= 0 {
		f.t.Errorf("timeout = %v, want more than zero", timeout)
	}

	now := time.Now()
	n := len(f.starts)
	if n > 0 {
		if gap := now.Sub(f.starts[n-1]); gap < Interval {
			f.t.Errorf("probe %d started %v after the one before it, want at least %v", n, gap, Interval)
		}
	}
	f.starts = append(f.starts, now)

	res, err := f.answer(n, timeout)
	time.Sleep(res.RTT)
	return res, err
}

func TestRepeat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		want := []Result{reply(20), reply(30), reply(40), reply(50)}
		p := &fakeProber{t: t, answer: func(n int, _ time.Duration) (Result, error) {
			return want[n%len(want)], nil
		}}

		start := time.Now()
		got, err := Repeat(t.Context(), p, target, len(want))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, want) || len(p.starts) != len(want) {
			t.Fatalf("sent %d probes\n got %+v\nwant %+v", len(p.starts), got, want)
		}
		if first := p.starts[0].Sub(start); first != 0 {
			t.Errorf("the first probe started after %v, want right away", first)
		}
		// 4 probes have 3 waits between them. A 4th one is before the first or after the last.
		if took := time.Since(start); took >= 4*Interval {
			t.Errorf("took %v, want less than %v: is there a wait before the first probe or after the last?", took, 4*Interval)
		}
	})
}

func TestRepeatLostProbes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Every second probe is lost, so it blocks for the whole timeout. fakeProber
		// checks that the next one is not sent too early to catch up.
		p := &fakeProber{t: t}
		p.answer = func(n int, timeout time.Duration) (Result, error) {
			if n%2 == 0 {
				time.Sleep(timeout)
				return Result{Status: StatusTimeout}, nil
			}
			return reply(20), nil
		}

		got, err := Repeat(t.Context(), p, target, 6)
		if err != nil {
			t.Fatalf("a lost probe must not be an error: %v", err)
		}
		lost := Result{Status: StatusTimeout}
		want := []Result{lost, reply(20), lost, reply(20), lost, reply(20)}
		if !slices.Equal(got, want) {
			t.Errorf("\n got %+v\nwant %+v", got, want)
		}
	})
}

func TestRepeatCanceledWhileWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &fakeProber{t: t, answer: func(int, time.Duration) (Result, error) {
			return reply(20), nil
		}}

		// Probes start at about 0s, 1s and 2s. Ctrl+C comes at 2.5s, during the wait.
		stopAt := 2500 * time.Millisecond
		ctx, cancel := context.WithTimeout(t.Context(), stopAt)
		defer cancel()

		start := time.Now()
		got, err := Repeat(ctx, p, target, 10)
		if err != nil {
			t.Errorf("err = %v, want nil: stopping early is not an error", err)
		}
		if want := []Result{reply(20), reply(20), reply(20)}; !slices.Equal(got, want) {
			t.Errorf("\n got %+v\nwant %+v", got, want)
		}
		if took := time.Since(start); took != stopAt {
			t.Errorf("returned after %v, want %v: it must not finish the wait first", took, stopAt)
		}
	})
}

func TestRepeatAlreadyCanceled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &fakeProber{t: t, answer: func(int, time.Duration) (Result, error) {
			return reply(20), nil
		}}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		got, err := Repeat(ctx, p, target, 3)
		if err != nil {
			t.Errorf("err = %v, want nil: stopping early is not an error", err)
		}
		if len(got) != 0 || len(p.starts) != 0 {
			t.Errorf("sent %d probes and got %d results, want none", len(p.starts), len(got))
		}
	})
}

func TestRepeatProbeFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		broken := errors.New("network is down")
		p := &fakeProber{t: t, answer: func(n int, _ time.Duration) (Result, error) {
			if n == 2 {
				return Result{}, broken
			}
			return reply(20), nil
		}}

		got, err := Repeat(t.Context(), p, target, 5)
		if !errors.Is(err, broken) {
			t.Errorf("err = %v, want it to wrap %q", err, broken)
		}
		if want := []Result{reply(20), reply(20)}; !slices.Equal(got, want) {
			t.Errorf("\n got %+v\nwant %+v", got, want)
		}
		if len(p.starts) != 3 {
			t.Errorf("sent %d probes, want 3: stop at the first one that fails", len(p.starts))
		}
	})
}
