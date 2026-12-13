package ledger

import (
	"errors"
	"fmt"
)

var (
	ErrEmptyChart           = errors.New("chart cannot be empty")
	ErrEmptyAccountCode     = errors.New("account code cannot be empty")
	ErrDuplicateAccountCode = errors.New("duplicate account code")
	ErrUnknownAccountType   = errors.New("unknown account type")
)

// Chart is a list of account specs that together form a plan of accounts.
// Charts are defined by business packages (internal/balance/defi/iris, ...)
// and passed to New.
type Chart []AccountSpec

// Validate checks the chart for structural problems: empty chart, empty
// account codes, duplicate AccountCodes and unknown AccountTypes.
func (c Chart) Validate() error {
	if len(c) == 0 {
		return ErrEmptyChart
	}
	seen := make(map[AccountCode]struct{}, len(c))
	for i, spec := range c {
		if spec.Code == "" {
			return fmt.Errorf("chart[%d]: %w", i, ErrEmptyAccountCode)
		}
		if !spec.Type.valid() {
			return fmt.Errorf("%w: %q for account %s", ErrUnknownAccountType, spec.Type, spec.Code)
		}
		if _, dup := seen[spec.Code]; dup {
			return fmt.Errorf("%w: %s", ErrDuplicateAccountCode, spec.Code)
		}
		seen[spec.Code] = struct{}{}
	}
	return nil
}
