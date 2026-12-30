package probe

import "time"

// Stats summarizes many probes sent to the same target.
type Stats struct {
	Sent     int     // probes that left this PC
	NotSent  int     // probes that could not be sent; they are not in Sent or LossPct
	Received int     // only the status passed to Summarize counts
	LossPct  float64 // 0 to 100; zero when nothing was sent

	// These cover received answers only. They are zero when nothing came back.
	Min, Avg, Max time.Duration

	// Jitter is the average absolute difference between each reply and the reply
	// before it. RTTs of 10, 20 and 15 ms give (10 + 5) / 2 = 7.5 ms.
	Jitter time.Duration
}

// Summarize computes Stats from results, which are in the order they were sent.
//
// want is the status of a good answer. For a destination it is StatusReply. For a
// router on the way it is StatusTTLExpired, because a router never sends a reply: it
// only says that the packet ran out of TTL. Any other status counts as lost, except
// StatusNotSent: a probe that never left this PC says nothing about the route.
func Summarize(results []Result, want Status) Stats {
	var stats Stats
	var prevRTT, pingSum, jitterSum time.Duration
	for _, res := range results {
		if res.Status == StatusNotSent {
			stats.NotSent++
			continue
		}
		stats.Sent++

		if res.Status != want {
			continue
		}

		if stats.Received == 0 {
			prevRTT = res.RTT
			stats.Min = res.RTT
			stats.Max = res.RTT
		}

		stats.Received++
		pingSum += res.RTT

		if res.RTT < stats.Min {
			stats.Min = res.RTT
		} else if res.RTT > stats.Max {
			stats.Max = res.RTT
		}

		jitterSum += (res.RTT - prevRTT).Abs()
		prevRTT = res.RTT
	}

	if stats.Sent == 0 {
		return stats
	}

	stats.LossPct = (float64(stats.Sent-stats.Received) / float64(stats.Sent)) * 100
	if stats.Received > 0 {
		stats.Avg = pingSum / time.Duration(stats.Received)
	}
	if stats.Received > 1 {
		stats.Jitter = jitterSum / time.Duration(stats.Received-1)
	}

	return stats
}

// SummarizeHops computes the Stats of every hop from the results of Watch. The last hop
// must be the destination, so its good answer is StatusReply. All the others are routers
// on the way, so theirs is StatusTTLExpired.
func SummarizeHops(results [][]Result) []Stats {
	stats := make([]Stats, len(results))
	for i, result := range results {
		if i == len(results)-1 {
			stats[i] = Summarize(result, StatusReply)
		} else {
			stats[i] = Summarize(result, StatusTTLExpired)
		}
	}
	return stats
}
