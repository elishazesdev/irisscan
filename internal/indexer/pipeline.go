package indexer

import (
	"strings"

	"github.com/elishazesdev/irisscan/internal/models"
)

// KindUnrouted marks a log whose topic0 the decoder does not know: it is kept
// raw (unrouted_events) instead of being dropped or failing the chunk.
const KindUnrouted = "unrouted"

// configEventKinds is the protocol-configuration vocabulary routed to
// config_events (EventsLib.sol:9-19). Anything else that is not a pod event
// and not a Claim/Claimable money-flow event is routed there too — the decoder
// only knows protocol ABIs, so "known but not listed" is still protocol state.
var configEventKinds = map[string]struct{}{
	"setowner": {}, "setfee": {}, "setfeerecipient": {}, "setvenueadapter": {},
	"enableblm": {}, "enablebondlltv": {}, "enabledata": {},
	"setnonce": {}, "setquotenonce": {}, "setauthorization": {},
}

// protocolOnlyKinds lists protocol events that are not tied to the pod
// lifecycle. The reducer does not know them (dynamicKinds must not be extended)
// — they must not reach ReduceChunk. Claim/Claimable already get an empty pod
// from the allowlist (ABI without a pod field); here it is the "OR by name"
// safety net.
var protocolOnlyKinds = map[string]struct{}{
	"claim":     {},
	"claimable": {},
}

// isPodEvent decides whether a decoded row belongs to the pod lifecycle.
// An empty pod means allowlist events (config events SetOwner/SetFee/...,
// Claim*): they are not about pods.
func isPodEvent(ev models.EventRow) bool {
	if ev.Pod == "" {
		return false
	}
	_, protocol := protocolOnlyKinds[strings.ToLower(strings.TrimSpace(ev.Kind))]
	return !protocol
}

// isClaimEvent reports the pod-less money-flow events. They never reach the
// reducer (no pod to fold), but they ARE part of the replayable history: the
// ledger books the solver/fee split of a close from the Claimable logs of the
// same transaction, and Claim drains that pool again.
func isClaimEvent(ev models.EventRow) bool {
	_, ok := protocolOnlyKinds[strings.ToLower(strings.TrimSpace(ev.Kind))]
	return ok
}

// ReplayableEvents selects, in chain order, the rows that are stored and later
// replayed: every pod event plus the Claim/Claimable money-flow events. The
// remaining protocol events (SetOwner, SetFee, SetParams, ...) stay out of the
// database — nothing reads them.
func ReplayableEvents(rows []models.EventRow) []models.EventRow {
	out := make([]models.EventRow, 0, len(rows))
	for _, r := range rows {
		if isPodEvent(r) || isClaimEvent(r) {
			out = append(out, r)
		}
	}
	return out
}

// ReducerEvents selects, in chain order, the rows the STATE reducer may fold:
// the pod lifecycle only.
//
// Claim/Claimable are replayable history — they are stored in position_events
// (see ReplayableEvents) and the LEDGER processor consumes them — but they
// carry no pod and are not a lifecycle kind. reducer.Apply rejects both cases
// ("empty pod", then "unknown kind"), so folding the raw RoutePod bucket kills
// the backfill on the very first Claimable. RebuildPods already applies this
// rule (storage/postgres: "Claim/Claimable rows are stored for the ledger
// replay but carry no pod"); this is the same rule for the live path.
func ReducerEvents(rows []models.EventRow) []models.EventRow {
	out := make([]models.EventRow, 0, len(rows))
	for _, r := range rows {
		if isPodEvent(r) {
			out = append(out, r)
		}
	}
	return out
}

// FilterPodEvents splits the rows after DecodeLogs into pod events (they go
// to the reducer and into position_events) and protocol events (dropped for
// the MVP: no DB table needed for them). The dropped rows are returned as a
// separate slice so the caller can log them at debug level.
//
// Deprecated: use RouteEvents — protocol events are no longer dropped.
func FilterPodEvents(rows []models.EventRow) (podRows, protocol []models.EventRow) {
	for _, r := range rows {
		if isPodEvent(r) {
			podRows = append(podRows, r)
		} else {
			protocol = append(protocol, r)
		}
	}
	return podRows, protocol
}

// Route is where one decoded row goes.
type Route int

const (
	// RoutePod — everything that is STORED in position_events: the pod
	// lifecycle plus Claim/Claimable. Not everything here reaches the state
	// reducer: Claim/Claimable carry no pod, so callers fold
	// ReducerEvents(pod), never the raw bucket.
	RoutePod Route = iota
	// RouteConfig — protocol configuration (SetFee, SetVenueAdapter, ...):
	// config_events, and fee_eras when it is a SetFee.
	RouteConfig
	// RouteUnrouted — unknown topic0: unrouted_events, raw.
	RouteUnrouted
)

// RouteEvents replaces FilterPodEvents: instead of dropping protocol events it
// routes every row by topic0-derived kind. This costs no extra eth_getLogs —
// the fetch is already address-only (Backfill.fetchChunk builds a FilterQuery
// with Addresses and no Topics); only the post-decode fan-out changes.
//
// Returns the three buckets in chain order.
func RouteEvents(rows []models.EventRow) (pod, config, unrouted []models.EventRow) {
	for _, r := range rows {
		switch routeOf(r) {
		case RoutePod:
			pod = append(pod, r)
		case RouteConfig:
			config = append(config, r)
		case RouteUnrouted:
			unrouted = append(unrouted, r)
		}
	}
	return pod, config, unrouted
}

// routeOf classifies one row. Order matters: the unrouted marker first (it has
// no pod by construction), then the replayable money-flow events, then the
// pod lifecycle, then protocol configuration.
func routeOf(r models.EventRow) Route {
	kind := strings.ToLower(strings.TrimSpace(r.Kind))
	if kind == KindUnrouted {
		return RouteUnrouted
	}
	if isClaimEvent(r) || isPodEvent(r) {
		return RoutePod
	}
	return RouteConfig
}

// IsConfigEventKind reports whether a kind is part of the known configuration
// vocabulary (used for metrics and for the EnableData cache invalidation).
func IsConfigEventKind(kind string) bool {
	_, ok := configEventKinds[strings.ToLower(strings.TrimSpace(kind))]
	return ok
}

// ToConfigEvents projects the config bucket onto the config_events row shape.
func ToConfigEvents(rows []models.EventRow) []models.ConfigEvent {
	out := make([]models.ConfigEvent, 0, len(rows))
	for _, r := range rows {
		out = append(out, models.ConfigEvent{
			ChainID:     r.ChainID,
			BlockNumber: r.BlockNumber,
			LogIndex:    r.LogIndex,
			BlockTs:     r.Timestamp,
			TxHash:      r.TxHash,
			Kind:        r.Kind,
			Payload:     r.Payload,
			Topic0:      r.Topic0,
		})
	}
	return out
}

// ToUnroutedEvents projects the unrouted bucket onto the unrouted_events shape.
func ToUnroutedEvents(rows []models.EventRow) []models.UnroutedEvent {
	out := make([]models.UnroutedEvent, 0, len(rows))
	for _, r := range rows {
		out = append(out, models.UnroutedEvent{
			ChainID:     r.ChainID,
			BlockNumber: r.BlockNumber,
			LogIndex:    r.LogIndex,
			Topic0:      r.Topic0,
			Raw:         r.Payload,
		})
	}
	return out
}
