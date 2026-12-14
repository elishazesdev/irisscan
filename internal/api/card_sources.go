package api

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/elishazesdev/irisscan/internal/calc"
	"github.com/elishazesdev/irisscan/internal/models"
)

func snapshotStaleAfter(interval time.Duration) time.Duration {
	if interval <= 0 {
		interval = defaultSnapshotInterval
	}
	return 3 * interval
}

func sourceMeta(blockTs, block int64, written time.Time, staleAfter time.Duration, now time.Time) SourceMeta {
	sampled := blockTs
	if sampled <= 0 && !written.IsZero() {
		sampled = written.Unix()
	}

	var b strings.Builder
	if sampled > 0 {
		b.WriteString("Last sampled ")
		b.WriteString(fmtTime(sampled))
	}
	if block > 0 {
		if b.Len() > 0 {
			b.WriteString(" · ")
		}
		b.WriteString("Block #")
		b.WriteString(thousands(block))
	}
	return SourceMeta{
		Label: b.String(),
		Stale: sampled > 0 && now.Sub(time.Unix(sampled, 0)) > staleAfter,
	}
}

func decimalIsZero(s string) bool {
	t := strings.TrimSpace(s)
	if t == "" {
		return false
	}
	v, ok := new(big.Int).SetString(t, 10)
	return ok && v.Sign() == 0
}

func decimalNonZero(s string) bool {
	t := strings.TrimSpace(s)
	if t == "" {
		return false
	}
	v, ok := new(big.Int).SetString(t, 10)
	return ok && v.Sign() != 0
}

func finiteFloat(f *float64) bool {
	return f != nil && !math.IsNaN(*f) && !math.IsInf(*f, 0)
}

func wadPercentText(wad string) string {
	p, err := calc.WadToPercent(wad)
	if err != nil {
		return ""
	}
	return strconv.FormatFloat(p, 'f', 2, 64) + "%"
}

func wadRatioText(wad string) string {
	f, ok := wadValue(wad)
	if !ok {
		return ""
	}
	return strconv.FormatFloat(f, 'f', 4, 64)
}

func venueRiskEmpty() VenueRisk {
	return VenueRisk{
		State: SliceEmpty,
		HF:    displayNoVenueSnapshot,
		Lltv:  displayNoVenueSnapshot,
	}
}

func venueRiskFailed() VenueRisk {
	return VenueRisk{
		State: SliceError,
		HF:    displayUnavailable,
		Lltv:  displayUnavailable,
	}
}

func venueRiskFrom(v models.VenueStateLatest, podVenue *int16, staleAfter time.Duration, now time.Time) VenueRisk {
	out := VenueRisk{
		State:      SliceOK,
		LltvSource: deref(v.LltvSource),
		Venue:      strconv.Itoa(int(v.VenueID)),
		Sampled:    sourceMeta(v.BlockTs, v.BlockNumber, v.UpdatedAt, staleAfter, now),
	}
	if podVenue != nil && int16(*podVenue) != v.VenueID {
		out.VenueMismatch = true
		out.Note = fmt.Sprintf(
			"Snapshot is for venue %d; the last indexed event points at venue %d.",
			v.VenueID, *podVenue)
	}

	switch {
	case v.VenueDebt != nil && decimalIsZero(*v.VenueDebt):
		// Confirmed by THIS slice: the venue holds no debt, so a ratio over it
		// is undefined — say so instead of printing a number or a dash.
		out.HF = displayNoVenueDebt
	case v.VenueHF != nil:
		if hf := wadRatioText(*v.VenueHF); hf != "" {
			out.HF = hf
		} else {
			out.HF = displayUnavailable
		}
	default:
		out.HF = displayUnavailable
	}

	if v.Lltv != nil {
		if pct := wadPercentText(*v.Lltv); pct != "" {
			out.Lltv = pct
		} else {
			out.Lltv = displayUnavailable
		}
	} else {
		out.Lltv = displayUnavailable
	}
	return out
}

func bondRiskEmpty() BondRisk {
	return BondRisk{
		State:    SliceEmpty,
		HF:       displayNoHealthSnapshot,
		Drawdown: displayNoHealthSnapshot,
	}
}

func bondRiskFailed() BondRisk {
	return BondRisk{
		State:    SliceError,
		HF:       displayUnavailable,
		Drawdown: displayUnavailable,
	}
}

// bondRiskFrom shapes one pod_health row into the two bond metrics.
//
// The five outcomes are deliberately distinct:
//
//	bond_requirement == 0        → "Not applicable" / "Not applicable"
//	drawdown NULL, obligation up → "Unavailable"  / "Unavailable"
//	drawdown measured 0          → "No drawdown"  / "0.00%"
//	drawdown > 0, HF finite      → the number      / the percent
//	drawdown > 0, HF missing     → "Unavailable"  / the percent
//
// A SQL NULL stays NULL all the way here (podHealthColumns does not COALESCE
// the two columns), so it can never be mistaken for a measured zero.
func bondRiskFrom(h models.PodHealth, staleAfter time.Duration, now time.Time) BondRisk {
	out := BondRisk{
		State:   SliceOK,
		Sampled: sourceMeta(0, h.BlockNumber, h.SnapshotAt, staleAfter, now),
	}
	drawdown := deref(h.BondDrawdown)

	switch {
	case decimalIsZero(h.BondRequirement):
		// The slice confirms there is no bond obligation at all.
		out.HF = displayNotApplicable
		out.Drawdown = displayNotApplicable

	case h.BondDrawdown == nil:
		// An active obligation, but this slice carries no measurement: the
		// inputs were unavailable. This is NOT "no drawdown".
		out.HF = displayUnavailable
		out.Drawdown = displayUnavailable

	case decimalIsZero(drawdown):
		// Measured: the floating leg never exceeded the fixed leg, so there is
		// no finite ratio — and a real, measured 0.00%.
		out.HF = displayNoDrawdown
		out.Drawdown = "0.00%"

	default:
		if pct := wadPercentText(drawdown); pct != "" {
			out.Drawdown = pct
		} else {
			out.Drawdown = displayUnavailable
		}
		if finiteFloat(h.BondHF) {
			out.HF = strconv.FormatFloat(*h.BondHF, 'f', -1, 64)
		} else {
			out.HF = displayUnavailable
		}
	}
	return out
}

func candidateEmpty() CandidateView {
	return CandidateView{
		State: "empty",
		Text:  displayNoHealthSnapshot,
		Tone:  "text-neutral-400",
	}
}

func candidateFailed() CandidateView {
	return CandidateView{
		State: "error",
		Text:  displayUnavailable,
		Tone:  "text-amber-400",
	}
}

func candidateFrom(h models.PodHealth) CandidateView {
	if h.Candidate {
		return CandidateView{
			State:   "candidate",
			Badge:   "[ LIQUIDATION CANDIDATE ]",
			Tone:    "text-red-400",
			Reasons: h.CandidateReasons,
		}
	}
	return CandidateView{
		State: "clear",
		Badge: "[ NOT A CANDIDATE ]",
		Tone:  "text-neutral-400",
	}
}

func exposureView(state string) ExposureView {
	switch calc.ExposureState(state) {
	case calc.ExposureDebtOutstanding:
		return ExposureView{Label: "[ DEBT OUTSTANDING ]", Tone: "text-neutral-300"}
	case calc.ExposureBondPending:
		return ExposureView{Label: "[ BOND PENDING ]", Tone: "text-amber-400"}
	case calc.ExposureDustOnly:
		return ExposureView{Label: "[ DUST ONLY ]", Tone: "text-neutral-400"}
	case calc.ExposureResolved:
		return ExposureView{Label: "[ RESOLVED ]", Tone: "text-neutral-400"}
	default:
		return ExposureView{Label: "[ UNKNOWN ]", Tone: "text-neutral-400"}
	}
}
