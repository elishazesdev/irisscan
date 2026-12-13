package api

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"github.com/elishazesdev/irisscan/internal/models"
)

// encodeCursor packs the keyset parts into a URL-safe opaque cursor:
// base64.RawURLEncoding("part:part:…").
func encodeCursor(parts ...string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strings.Join(parts, ":")))
}

// decodeCursor decodes a raw cursor and checks the exact part count. Any
// failure — bad base64 or a wrong number of parts — means an invalid cursor;
// the caller maps the error to 400 bad_request "invalid cursor".
func decodeCursor(raw string, want int) ([]string, error) {
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid cursor: %w", err)
	}
	parts := strings.Split(string(b), ":")
	if len(parts) != want {
		return nil, fmt.Errorf("invalid cursor: got %d parts, want %d", len(parts), want)
	}
	return parts, nil
}

// podCursor encodes the pods keyset (state_block, pod) — the ORDER BY of
// listPodsSQL is (state_block DESC, pod DESC).
func podCursor(p models.PodUpsert) string {
	return encodeCursor(strconv.FormatInt(p.StateBlock, 10), p.Pod)
}

// decodePodCursor decodes the pods keyset into (state_block, pod) for
// ListPods.
func decodePodCursor(raw string) (int64, string, error) {
	parts, err := decodeCursor(raw, 2)
	if err != nil {
		return 0, "", err
	}
	block, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, "", fmt.Errorf("invalid cursor: state_block %q", parts[0])
	}
	return block, parts[1], nil
}

// eventCursor encodes the events keyset (block_number, log_index) — the
// ORDER BY of listPodEventsSQL is (block_number DESC, log_index DESC).
func eventCursor(e models.EventRow) string {
	return encodeCursor(strconv.FormatInt(e.BlockNumber, 10), strconv.FormatInt(int64(e.LogIndex), 10))
}

// decodeEventCursor decodes the events keyset into (block_number, log_index)
// for ListPodEvents.
func decodeEventCursor(raw string) (int64, int32, error) {
	parts, err := decodeCursor(raw, 2)
	if err != nil {
		return 0, 0, err
	}
	block, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid cursor: block_number %q", parts[0])
	}
	logIndex, err := strconv.ParseInt(parts[1], 10, 32)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid cursor: log_index %q", parts[1])
	}
	return block, int32(logIndex), nil
}

// healthCursor encodes the health keyset (pod) — the ORDER BY of
// latestPodHealthSQL is pod DESC.
func healthCursor(h models.PodHealth) string {
	return encodeCursor(h.Pod)
}

// decodeHealthCursor decodes the health keyset into the after-pod value for
// LatestPodHealth.
func decodeHealthCursor(raw string) (string, error) {
	parts, err := decodeCursor(raw, 1)
	if err != nil {
		return "", err
	}
	return parts[0], nil
}
