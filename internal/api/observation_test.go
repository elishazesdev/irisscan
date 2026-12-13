package api

import (
	"context"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/stretchr/testify/require"
)

// obsBase is the anchor of the session fixtures.
var obsBase = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

// obsStamps builds the reference history of the card example: three bursts of
// snapshots at the 60s cadence, separated by holes of 5 and 9 minutes.
//
//	session 1: 0..1200s   (20 min, 21 slices)
//	session 2: 1500..1860s ( 6 min,  7 slices)
//	session 3: 2400..3300s (15 min, 16 slices)
//
// → "OBSERVATION · 3 sessions · 41 min · last 12 min ago" at now = +12 min.
func obsStamps() []time.Time { return obsStampsAt(obsBase) }

// obsStampsAt is the same three bursts anchored at base.
func obsStampsAt(base time.Time) []time.Time {
	var out []time.Time
	burst := func(from, to int) {
		for s := from; s <= to; s += 60 {
			out = append(out, base.Add(time.Duration(s)*time.Second))
		}
	}
	burst(0, 1200)
	burst(1500, 1860)
	burst(2400, 3300)
	return out
}

// TestBuildObservationSplitsOnDoubleInterval: a gap STRICTLY greater than 2×
// the snapshot interval starts a new session; a gap of exactly 2× does not.
func TestBuildObservationSplitsOnDoubleInterval(t *testing.T) {
	r := require.New(t)
	const interval = time.Minute

	// 120s gap == 2×interval → still one session.
	same := []time.Time{
		obsBase,
		obsBase.Add(60 * time.Second),
		obsBase.Add(180 * time.Second),
	}
	obs := BuildObservation(same, interval, obsBase.Add(200*time.Second))
	r.Len(obs.Sessions, 1, "a gap of exactly 2×interval must not split")
	r.Equal(3, obs.Slices)

	// 121s gap > 2×interval → two sessions.
	split := []time.Time{
		obsBase,
		obsBase.Add(60 * time.Second),
		obsBase.Add(181 * time.Second),
	}
	obs = BuildObservation(split, interval, obsBase.Add(200*time.Second))
	r.Len(obs.Sessions, 2, "a gap greater than 2×interval must split")
	r.Equal(2, obs.Sessions[0].Slices)
	r.Equal(1, obs.Sessions[1].Slices)
}

// TestBuildObservationSummary is the card line of the specification, computed
// from the reference history.
func TestBuildObservationSummary(t *testing.T) {
	r := require.New(t)

	obs := BuildObservation(obsStamps(), time.Minute, obsBase.Add(3300*time.Second+12*time.Minute))
	r.Equal("OBSERVATION · 3 sessions · 41 min · last 12 min ago", obs.Summary)
	r.Len(obs.Sessions, 3)
	r.Equal(41, obs.Minutes, "summed session time")
	r.Equal(12, obs.LastAgoMinutes)
	r.Equal(9, obs.MaxGapMinutes, "the largest hole is 540s between session 2 and 3")
	r.Equal(44, obs.Slices)
	r.False(obs.Stale, "12 minutes is fresh")

	// The input order must not matter: the store returns newest-first.
	reversed := obsStamps()
	for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
		reversed[i], reversed[j] = reversed[j], reversed[i]
	}
	rev := BuildObservation(reversed, time.Minute, obsBase.Add(3300*time.Second+12*time.Minute))
	r.Equal(obs.Summary, rev.Summary, "order of the input must not change the result")
}

// TestBuildObservationStale: the newest slice older than an hour flips the
// card to STALE DATA.
func TestBuildObservationStale(t *testing.T) {
	r := require.New(t)
	last := obsBase.Add(3300 * time.Second)

	fresh := BuildObservation(obsStamps(), time.Minute, last.Add(59*time.Minute))
	r.False(fresh.Stale, "59 min is still fresh")

	stale := BuildObservation(obsStamps(), time.Minute, last.Add(61*time.Minute))
	r.True(stale.Stale, "61 min must be reported as stale")
	r.Equal(61, stale.LastAgoMinutes)
}

// TestBuildObservationEmptyHistory: no snapshots → no sessions, no summary,
// no staleness — the template shows "NO SNAPSHOTS" instead of a count.
func TestBuildObservationEmptyHistory(t *testing.T) {
	r := require.New(t)
	obs := BuildObservation(nil, time.Minute, obsBase)
	r.Empty(obs.Sessions)
	r.Zero(obs.Slices)
	r.Empty(obs.Summary)
	r.False(obs.Stale)
}

// TestBuildObservationSingleSlice: one snapshot is one session of zero length.
func TestBuildObservationSingleSlice(t *testing.T) {
	r := require.New(t)
	obs := BuildObservation([]time.Time{obsBase}, time.Minute, obsBase.Add(time.Minute))
	r.Len(obs.Sessions, 1)
	r.Equal(1, obs.Slices)
	r.Zero(obs.Minutes)
	r.Equal(1, obs.LastAgoMinutes)
	r.Zero(obs.MaxGapMinutes)
}

// TestSessionLabel pins the plural the card line prints.
func TestSessionLabel(t *testing.T) {
	for n, want := range map[int]string{
		1: "1 session", 2: "2 sessions", 4: "4 sessions",
		5: "5 sessions", 11: "11 sessions", 12: "12 sessions",
	} {
		if got := sessionLabel(n); got != want {
			t.Errorf("sessionLabel(%d) = %q, want %q", n, got, want)
		}
	}
}

// liveFeedWording is the lint pattern the Makefile enforces on views/; keeping
// it here too means `go test` catches a regression even when make lint is not
// run. The last alternatives are the V4 ban on a lifecycle word that is simply
// wrong next to a pod whose debt is 0, and the V6.7 ban on the "earned"
// wording (the fee recipient's share is accrued, not claimed).
var liveFeedWording = regexp.MustCompile(`real-time|каждые [0-9]+ (минут|секунд)|непрерывн|просрочен|заработа`)

// TestViewsBanLiveFeedWording: pod_health is a sampled history with holes, so
// the templates may never describe it as a feed.
func TestViewsBanLiveFeedWording(t *testing.T) {
	err := filepath.WalkDir("../../views", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".tmpl") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if loc := liveFeedWording.FindStringIndex(line); loc != nil {
				t.Errorf("%s:%d: banned wording %q — pod_health is a sampled history: %s",
					path, i+1, line[loc[0]:loc[1]], strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk views: %v", err)
	}
}

// TestPodCardObservationHTML renders the block: the session line, the max gap
// and the stale banner all come from the same history.
func TestPodCardObservationHTML(t *testing.T) {
	// Anchor the history so the newest slice is exactly 12 minutes old at
	// render time — the card computes "last" against time.Now().
	base := time.Now().Add(-(3300 + 12*60) * time.Second)

	store := cardStore(samplePodCard(podA), nil)
	store.podHealthHistory = func(context.Context, int32, string, *int64, *int64, int) ([]models.PodHealth, error) {
		return healthHistory(base), nil
	}
	srv := newTestServer(store, nil, Config{Mode: string(ModeRelease)})

	body := assertHTML(t, do(srv, "/pods/"+podA), http.StatusOK)
	require.Contains(t, body, "OBSERVATION · 3 sessions · 41 min · last 12 min ago")
	require.Contains(t, body, "MAX GAP 9 min")
	require.NotContains(t, body, "STALE DATA", "12 minutes old is fresh")
}

// TestPodCardObservationStaleHTML: the same history, an hour and a half later
// → the banner flips.
func TestPodCardObservationStaleHTML(t *testing.T) {
	base := time.Now().Add(-(3300 + 90*60) * time.Second)

	store := cardStore(samplePodCard(podA), nil)
	store.podHealthHistory = func(context.Context, int32, string, *int64, *int64, int) ([]models.PodHealth, error) {
		return healthHistory(base), nil
	}
	srv := newTestServer(store, nil, Config{Mode: string(ModeRelease)})

	body := assertHTML(t, do(srv, "/pods/"+podA), http.StatusOK)
	require.Contains(t, body, "STALE DATA")
}

// TestPodCardNoSnapshotsHTML: no history at all → the block says so instead of
// rendering a session count.
func TestPodCardNoSnapshotsHTML(t *testing.T) {
	store := cardStore(samplePodCard(podA), nil)
	srv := newTestServer(store, nil, Config{Mode: string(ModeRelease)})

	body := assertHTML(t, do(srv, "/pods/"+podA), http.StatusOK)
	require.Contains(t, body, "NO SNAPSHOTS")
	require.NotContains(t, body, "OBSERVATION ·")
}

// healthHistory builds the reference history as pod_health rows (newest-first,
// the order the store returns them in).
func healthHistory(base time.Time) []models.PodHealth {
	stamps := obsStampsAt(base)
	out := make([]models.PodHealth, 0, len(stamps))
	for i := len(stamps) - 1; i >= 0; i-- {
		out = append(out, models.PodHealth{Pod: podA, SnapshotAt: stamps[i]})
	}
	return out
}
