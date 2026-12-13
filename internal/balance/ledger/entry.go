package ledger

import (
	"fmt"
	"math/big"
	"time"
)

// Line is one leg of a double-entry posting. Amount is always positive and
// denominated in Asset; the direction is given by IsDebit.
type Line struct {
	Account AccountCode
	Asset   Asset
	IsDebit bool
	Amount  *big.Int
}

func (l Line) clone() Line {
	c := l
	if l.Amount != nil {
		c.Amount = new(big.Int).Set(l.Amount)
	}
	return c
}

// EventRef points back to the on-chain (or off-chain) event that caused an
// entry, so a journal can be audited against its source.
type EventRef struct {
	// Source is the protocol/chain that emitted the event,
	// e.g. "ethereum:aave_v3", "eigenlayer".
	Source string
	// Block is the block number of the event.
	Block uint64
	// TxHash is the transaction hash.
	TxHash string
	// LogIndex is the log index inside the transaction.
	LogIndex uint
	// EventType is the semantic type of the event,
	// e.g. "Supply", "Borrow", "WithdrawalQueued".
	EventType string
}

// Key returns a deterministic idempotency key for the event,
// e.g. "ethereum:aave_v3:0xabc...:12". Source should include the chain so
// that keys never collide across networks.
func (r EventRef) Key() string {
	return fmt.Sprintf("%s:%s:%d", r.Source, r.TxHash, r.LogIndex)
}

// Entry is an immutable journal record. Entries are never mutated after they
// are posted; mistakes are corrected by posting a reversing entry.
type Entry struct {
	ID             int
	Ts             time.Time
	IdempotencyKey string
	Event          EventRef
	Desc           string
	// ReversesEntryID is set when this entry is a reversal of another entry.
	ReversesEntryID *int
	Lines           []Line
}

// clone returns a deep copy: the returned entry shares no pointers with the
// original, so callers cannot mutate engine state through it.
func (e Entry) clone() Entry {
	c := e
	if e.ReversesEntryID != nil {
		id := *e.ReversesEntryID
		c.ReversesEntryID = &id
	}
	if e.Lines != nil {
		c.Lines = make([]Line, len(e.Lines))
		for i, l := range e.Lines {
			c.Lines[i] = l.clone()
		}
	}
	return c
}
