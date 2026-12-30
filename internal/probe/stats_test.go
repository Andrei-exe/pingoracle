package probe

import (
	"slices"
	"testing"
	"time"
)

func reply(ms int) Result {
	return Result{Status: StatusReply, RTT: time.Duration(ms) * time.Millisecond}
}

func TestSummarize(t *testing.T) {
	timeout := Result{Status: StatusTimeout}
	expired := Result{Status: StatusTTLExpired, RTT: 99 * time.Millisecond}
	ms := time.Millisecond

	tests := []struct {
		name string
		in   []Result
		want Stats
	}{
		{"no probes", nil, Stats{}},
		{
			"all replies",
			[]Result{reply(10), reply(20), reply(15)},
			Stats{Sent: 3, Received: 3, Min: 10 * ms, Avg: 15 * ms, Max: 20 * ms, Jitter: 7500 * time.Microsecond},
		},
		{
			"one lost: jitter skips over the gap",
			[]Result{reply(10), timeout, reply(20), reply(30)},
			Stats{Sent: 4, Received: 3, LossPct: 25, Min: 10 * ms, Avg: 20 * ms, Max: 30 * ms, Jitter: 10 * ms},
		},
		{
			"everything lost",
			[]Result{timeout, timeout},
			Stats{Sent: 2, LossPct: 100},
		},
		{
			"a single reply has no jitter",
			[]Result{reply(12)},
			Stats{Sent: 1, Received: 1, Min: 12 * ms, Avg: 12 * ms, Max: 12 * ms},
		},
		{
			"an answer from a router is not a reply",
			[]Result{reply(10), expired},
			Stats{Sent: 2, Received: 1, LossPct: 50, Min: 10 * ms, Avg: 10 * ms, Max: 10 * ms},
		},
		{
			"the first probe is lost",
			[]Result{timeout, reply(20), reply(30), reply(40)},
			Stats{Sent: 4, Received: 3, LossPct: 25, Min: 20 * ms, Avg: 30 * ms, Max: 40 * ms, Jitter: 10 * ms},
		},
		{
			"the first answer is from a router",
			[]Result{expired, reply(10)},
			Stats{Sent: 2, Received: 1, LossPct: 50, Min: 10 * ms, Avg: 10 * ms, Max: 10 * ms},
		},
		{
			"only routers answered",
			[]Result{expired, expired},
			Stats{Sent: 2, LossPct: 100},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Summarize(tt.in, StatusReply); got != tt.want {
				t.Errorf("\n got %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

// A router on the way answers with StatusTTLExpired. Without this, every middle hop
// would show 100% loss.
func TestSummarizeRouter(t *testing.T) {
	timeout := Result{Status: StatusTimeout}
	ms := time.Millisecond

	tests := []struct {
		name string
		in   []Result
		want Stats
	}{
		{"no probes", nil, Stats{}},
		{
			"every probe answered",
			[]Result{router(1, 10), router(1, 20), router(1, 15)},
			Stats{Sent: 3, Received: 3, Min: 10 * ms, Avg: 15 * ms, Max: 20 * ms, Jitter: 7500 * time.Microsecond},
		},
		{
			"one lost: jitter skips over the gap",
			[]Result{router(1, 10), timeout, router(1, 20), router(1, 30)},
			Stats{Sent: 4, Received: 3, LossPct: 25, Min: 10 * ms, Avg: 20 * ms, Max: 30 * ms, Jitter: 10 * ms},
		},
		{
			"a silent router",
			[]Result{timeout, timeout},
			Stats{Sent: 2, LossPct: 100},
		},
		{
			// The route got shorter, so the destination answered in the router's place.
			// Its ping must not end up in the router's numbers.
			"a reply from the destination is not an answer from the router",
			[]Result{reply(90), router(1, 10), router(1, 20), reply(90)},
			Stats{Sent: 4, Received: 2, LossPct: 50, Min: 10 * ms, Avg: 15 * ms, Max: 20 * ms, Jitter: 10 * ms},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Summarize(tt.in, StatusTTLExpired); got != tt.want {
				t.Errorf("\n got %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

// A probe that never left this PC is not loss on the route. If it counted as loss, a
// Wi-Fi drop would make every router on the way look bad.
func TestSummarizeNotSent(t *testing.T) {
	timeout := Result{Status: StatusTimeout}
	notSent := Result{Status: StatusNotSent}
	ms := time.Millisecond

	tests := []struct {
		name   string
		in     []Result
		status Status
		want   Stats
	}{
		{
			"not sent is not lost",
			[]Result{reply(10), notSent, reply(20), reply(30)},
			StatusReply,
			Stats{Sent: 3, NotSent: 1, Received: 3, Min: 10 * ms, Avg: 20 * ms, Max: 30 * ms, Jitter: 10 * ms},
		},
		{
			"not sent and lost are counted apart",
			[]Result{reply(10), notSent, timeout, reply(20), reply(30)},
			StatusReply,
			Stats{Sent: 4, NotSent: 1, Received: 3, LossPct: 25, Min: 10 * ms, Avg: 20 * ms, Max: 30 * ms, Jitter: 10 * ms},
		},
		{
			"the first probe is not sent",
			[]Result{notSent, reply(20), reply(30)},
			StatusReply,
			Stats{Sent: 2, NotSent: 1, Received: 2, Min: 20 * ms, Avg: 25 * ms, Max: 30 * ms, Jitter: 10 * ms},
		},
		{
			"the only sent probe is lost",
			[]Result{notSent, timeout},
			StatusReply,
			Stats{Sent: 1, NotSent: 1, LossPct: 100},
		},
		{
			"nothing could be sent",
			[]Result{notSent, notSent},
			StatusReply,
			Stats{NotSent: 2},
		},
		{
			"the same rule for a router",
			[]Result{router(1, 10), notSent, router(1, 20)},
			StatusTTLExpired,
			Stats{Sent: 2, NotSent: 1, Received: 2, Min: 10 * ms, Avg: 15 * ms, Max: 20 * ms, Jitter: 10 * ms},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Summarize(tt.in, tt.status); got != tt.want {
				t.Errorf("\n got %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestSummarizeHops(t *testing.T) {
	ms := time.Millisecond

	tests := []struct {
		name string
		in   [][]Result
		want []Stats
	}{
		{"no hops", nil, nil},
		{
			"routers and a destination",
			[][]Result{
				{router(1, 1), router(1, 3)},
				{silent, silent},
				{arrived(20), arrived(30)},
			},
			[]Stats{
				{Sent: 2, Received: 2, Min: 1 * ms, Avg: 2 * ms, Max: 3 * ms, Jitter: 2 * ms},
				{Sent: 2, LossPct: 100},
				{Sent: 2, Received: 2, Min: 20 * ms, Avg: 25 * ms, Max: 30 * ms, Jitter: 10 * ms},
			},
		},
		{
			"the destination is the only hop",
			[][]Result{{arrived(1)}},
			[]Stats{{Sent: 1, Received: 1, Min: 1 * ms, Avg: 1 * ms, Max: 1 * ms}},
		},
		{
			// The route got longer, so the last probe ran out of TTL one router too early.
			"a router answers in place of the destination",
			[][]Result{
				{router(1, 1), router(1, 1)},
				{arrived(20), router(9, 15)},
			},
			[]Stats{
				{Sent: 2, Received: 2, Min: 1 * ms, Avg: 1 * ms, Max: 1 * ms},
				{Sent: 2, Received: 1, LossPct: 50, Min: 20 * ms, Avg: 20 * ms, Max: 20 * ms},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SummarizeHops(tt.in); !slices.Equal(got, tt.want) {
				t.Errorf("\n got %+v\nwant %+v", got, tt.want)
			}
		})
	}
}
