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
	// TODO(andrei): ROADMAP 0.3
	//
	// Watch out for:
	//   - no results at all, and 100% loss: do not divide by zero
	//   - integer division when computing LossPct
	//   - jitter needs at least two replies
	return Stats{}
}
