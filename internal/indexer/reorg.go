package indexer

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"log/slog"
	"math/big"

	"github.com/elishazesdev/irisscan/internal/models"
)

// reorgWindow is the ancestor search window below the cursor (blocks).
// Beyond it we do not roll back: no proof of canonicity — fatal error.
const reorgWindow = 128

// handleReorg checks that the cursor sits on a canonical block and, on a
// reorg, rolls the state back to the common ancestor. Detection:
// HeaderByNumber(cursor).Hash != cursor.Hash. Ancestor search: downwards from
// cursor to max(deployBlock, cursor-128); a candidate b is accepted if
//   - an event exists at b and its block_hash (position_events) equals the
//     chain header hash of b — b is proven canonical for our snapshot; or
//   - there are no events up to b at all — then only b == deployBlock (the
//     root, whose hash is known from the deploy and does not depend on our
//     history).
//
// On acceptance: RollbackTo(b+1, hash(b)) (deletes events >= b+1, cursor := b)
// and MANDATORY RebuildPods — without the rebuild the pods snapshot is
// inconsistent. Returns the cursor to resume reading from (b+1 goes in the
// next chunk).
func handleReorg(
	ctx context.Context,
	store BackfillStore,
	headers HeaderBackend,
	logger *slog.Logger,
	chainID int32,
	deployBlock uint64,
	cursor models.Cursor,
	reducer *Reducer,
) (models.Cursor, error) {
	hdr, err := headers.HeaderByNumber(ctx, new(big.Int).SetUint64(uint64(cursor.LastBlock)))
	if err != nil {
		return cursor, fmt.Errorf("header of cursor block %d: %w", cursor.LastBlock, err)
	}
	if bytes.Equal(hdr.Hash().Bytes(), cursor.Hash) {
		return cursor, nil // cursor is canonical — no reorg
	}
	if logger == nil {
		logger = slog.Default()
	}
	logger.Warn("reorg detected: cursor block is not canonical",
		"block", cursor.LastBlock,
		"cursor_hash", "0x"+hex.EncodeToString(cursor.Hash),
		"chain_hash", hdr.Hash().Hex())

	lower := int64(deployBlock)
	if cursor.LastBlock > reorgWindow && cursor.LastBlock-reorgWindow > lower {
		lower = cursor.LastBlock - reorgWindow
	}

	var (
		ancestor     int64
		ancestorHash []byte
		found        bool
	)
	b := cursor.LastBlock
	for {
		h := hdr // for b == cursor.LastBlock the header is already fetched
		if b != cursor.LastBlock {
			if h, err = headers.HeaderByNumber(ctx, big.NewInt(b)); err != nil {
				return cursor, fmt.Errorf("header of block %d: %w", b, err)
			}
		}
		evBlock, evHash, ok, err := store.LastEventBlockAtOrBefore(ctx, chainID, b)
		if err != nil {
			return cursor, fmt.Errorf("last stored event at or before %d: %w", b, err)
		}
		switch {
		case ok && evBlock == b && bytes.Equal(evHash, h.Hash().Bytes()):
			ancestor, ancestorHash, found = b, h.Hash().Bytes(), true
		case !ok && b == int64(deployBlock):
			ancestor, ancestorHash, found = b, h.Hash().Bytes(), true
		}
		if found || b <= lower {
			break
		}
		b--
	}
	if !found {
		return cursor, fmt.Errorf(
			"reorg: no common ancestor within window [%d..%d] (%d blocks): "+
				"check RPC depth/consistency, refusing to rollback blindly",
			lower, cursor.LastBlock, cursor.LastBlock-lower+1)
	}

	if err := store.RollbackTo(ctx, chainID, ancestor+1, ancestorHash); err != nil {
		return cursor, fmt.Errorf("rollback to ancestor %d: %w", ancestor, err)
	}
	pods, err := store.RebuildPods(ctx, chainID, reducer.Folder())
	if err != nil {
		return cursor, fmt.Errorf("rebuild pods after rollback: %w", err)
	}
	logger.Info("reorg handled",
		"fork_block", ancestor,
		"removed_blocks", cursor.LastBlock-ancestor,
		"pods_rebuilt", pods)

	return models.Cursor{ChainID: chainID, LastBlock: ancestor, Hash: ancestorHash}, nil
}
