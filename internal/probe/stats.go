package probe

import "time"

// Stats summarizes many probes sent to the same target.
type Stats struct {
	Sent     int
	Received int     // only StatusReply counts
	LossPct  float64 // 0 to 100

	// These cover received replies only. They are zero when nothing came back.
	Min, Avg, Max time.Duration

	// Jitter is the average absolute difference between each reply and the reply
	// before it. RTTs of 10, 20 and 15 ms give (10 + 5) / 2 = 7.5 ms.
	Jitter time.Duration
}

// Summarize computes Stats from results, which are in the order they were sent.
func Summarize(results []Result) Stats {
	var stats Stats
	stats.Sent = len(results)
	if stats.Sent == 0 {
		return Stats{}
	}

	var prevRTT, pingSum, jitterSum time.Duration
	for _, res := range results {
		if res.Status != StatusReply {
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

	stats.LossPct = (float64(stats.Sent-stats.Received) / float64(stats.Sent)) * 100
	if stats.Received > 0 {
		stats.Avg = pingSum / time.Duration(stats.Received)
	}
	if stats.Received > 1 {
		stats.Jitter = jitterSum / time.Duration(stats.Received-1)
	}

	return stats
}
