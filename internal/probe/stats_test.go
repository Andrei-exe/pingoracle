package probe

import (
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
			if got := Summarize(tt.in); got != tt.want {
				t.Errorf("\n got %+v\nwant %+v", got, tt.want)
			}
		})
	}
}
