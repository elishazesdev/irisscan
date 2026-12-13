package api

// Observation turns a pod's pod_health history into observation sessions.
//
// pod_health is a SAMPLED history, not a feed: the worker writes a slice every
// health_snapshot_interval while it runs, and the gaps between bursts are real
// (manual runs, restarts, retention). Rendering the raw row count as if the
// pod were watched continuously would be a lie, so the card reports what the
// data actually is — how many sessions of observation there were, how long
// they lasted, when the last one ended and how big the largest hole was.

import (
	"fmt"
	"sort"
	"time"
)

// observationStaleAfter is how old the newest slice may be before the card
// says the data is stale. One hour: six snapshot intervals at the default
// cadence, so a worker that is merely a bit late never trips it.
const observationStaleAfter = time.Hour

// ObservationSession is one uninterrupted burst of snapshots: from the first
// slice to the last, with the number of slices it contains.
type ObservationSession struct {
	StartedAt time.Time
	EndedAt   time.Time
	Slices    int
	Minutes   int
}

// Observation is the whole history of one pod, split into sessions.
type Observation struct {
	Sessions []ObservationSession
	// Slices is the number of snapshots behind the sessions.
	Slices int
	// Minutes is the summed wall time of the sessions — how long the pod was
	// actually under observation, not the age of the oldest row.
	Minutes int
	// LastAgoMinutes is the age of the newest slice.
	LastAgoMinutes int
	// MaxGapMinutes is the largest hole between two consecutive slices. It is
	// kept as its own number: the session split is a threshold decision, the
	// gap is a measurement.
	MaxGapMinutes int
	// Stale is true when the newest slice is older than observationStaleAfter.
	Stale bool
	// Summary is the one-line card text, e.g.
	// "OBSERVATION · 3 sessions · 41 min · last 12 min ago".
	Summary string
}

// BuildObservation splits snapshots into sessions. The input may arrive in
// either order; it is sorted oldest-first here. A gap STRICTLY greater than
// 2×interval starts a new session — exactly twice the sampling period, so a
// single missed tick does not fragment the history while a real hole does.
// An interval <= 0 falls back to defaultSnapshotInterval.
//
// An empty history yields a zero Observation (Summary empty): the template
// says there is nothing to show instead of inventing a session.
func BuildObservation(snapshots []time.Time, interval time.Duration, now time.Time) Observation {
	if interval <= 0 {
		interval = defaultSnapshotInterval
	}
	if len(snapshots) == 0 {
		return Observation{}
	}

	ts := append([]time.Time(nil), snapshots...)
	sort.Slice(ts, func(i, j int) bool { return ts[i].Before(ts[j]) })

	threshold := 2 * interval
	var obs Observation
	start, prev := ts[0], ts[0]
	slices := 1
	flush := func() {
		obs.Sessions = append(obs.Sessions, ObservationSession{
			StartedAt: start,
			EndedAt:   prev,
			Slices:    slices,
			Minutes:   int(prev.Sub(start).Round(time.Minute) / time.Minute),
		})
		obs.Slices += slices
		obs.Minutes += int(prev.Sub(start).Round(time.Minute) / time.Minute)
	}

	for i := 1; i < len(ts); i++ {
		gap := ts[i].Sub(prev)
		if int(gap/time.Minute) > obs.MaxGapMinutes {
			obs.MaxGapMinutes = int(gap / time.Minute)
		}
		if gap > threshold {
			flush()
			start = ts[i]
			slices = 0
		}
		prev = ts[i]
		slices++
	}
	flush()

	last := ts[len(ts)-1]
	obs.LastAgoMinutes = int(now.Sub(last) / time.Minute)
	if obs.LastAgoMinutes < 0 {
		obs.LastAgoMinutes = 0
	}
	obs.Stale = now.Sub(last) > observationStaleAfter
	obs.Summary = fmt.Sprintf("OBSERVATION · %s · %d min · last %d min ago",
		sessionLabel(len(obs.Sessions)), obs.Minutes, obs.LastAgoMinutes)
	return obs
}

// sessionLabel renders the session count for the card line: 1 session /
// 3 sessions.
func sessionLabel(n int) string {
	if n == 1 {
		return fmt.Sprintf("%d session", n)
	}
	return fmt.Sprintf("%d sessions", n)
}
