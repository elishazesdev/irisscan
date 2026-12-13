package analytics

import (
	"context"
	"testing"

	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/stretchr/testify/require"
)

// TestConverterRejectsMalformedPayloads guards the fix for the panicking
// payload helpers: mustDec/bigFromPtr used to panic on anything that was not
// an unsigned decimal, and the panic took the analytics goroutine — and with
// it the process — down. Every case here must return an error, never panic.
func TestConverterRejectsMalformedPayloads(t *testing.T) {
	conv := NewConverter(&fakeEnricher{})

	good := takeRow(t, 100, testPodA)
	accrue := func(payload string) models.EventRow {
		return models.EventRow{
			ChainID: 1, BlockNumber: 100, LogIndex: 1,
			TxHash: txHash(100), Pod: testPodA, Kind: "Accrue",
			Timestamp: 1_700_000_100, Payload: []byte(payload),
		}
	}

	cases := []struct {
		name string
		row  models.EventRow
	}{
		{"take duration is not a decimal", func() models.EventRow {
			r := good
			r.Payload = []byte(`{"duration":"not-a-number","overduePeriod":"1",` +
				`"fixedRate":"1","overdueRate":"1","bondLltv":"1","venueBitmap":"1"}`)
			return r
		}()},
		{"take duration is empty", func() models.EventRow {
			r := good
			r.Payload = []byte(`{"duration":"","overduePeriod":"1",` +
				`"fixedRate":"1","overdueRate":"1","bondLltv":"1","venueBitmap":"1"}`)
			return r
		}()},
		{"take collateral is not a decimal", func() models.EventRow {
			r := good
			bad := "twelve"
			r.Collateral = &bad
			return r
		}()},
		{"take collateral index is not a decimal", func() models.EventRow {
			r := good
			bad := "1.5"
			r.CollateralIndex = &bad
			return r
		}()},
		{"take payload is not json", func() models.EventRow {
			r := good
			r.Payload = []byte("{not json")
			return r
		}()},
		{"take payload is missing", func() models.EventRow {
			r := good
			r.Payload = nil
			return r
		}()},
		{"accrue amount is not a decimal", accrue(
			`{"fixedLeg":"x","floatingLeg":"1","surplus":"1",` +
				`"newCollateralIndex":"1","newDebtIndex":"1"}`)},
		{"accrue amount is missing", accrue(`{"fixedLeg":"1"}`)},
		{"unknown kind", models.EventRow{
			ChainID: 1, BlockNumber: 100, LogIndex: 2,
			TxHash: txHash(100), Pod: testPodA, Kind: "NotAnEvent",
			Timestamp: 1_700_000_100,
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := require.New(t)
			// A panic here fails the test run — that IS the regression guard.
			_, err := conv.Event(context.Background(), tc.row)
			r.Error(err, "a malformed payload must surface as an error")
		})
	}
}

// TestConverterAcceptsAWellFormedTake is the positive control for the table
// above: the same fixture converts cleanly when nothing is broken.
func TestConverterAcceptsAWellFormedTake(t *testing.T) {
	r := require.New(t)
	conv := NewConverter(&fakeEnricher{})

	ev, err := conv.Event(context.Background(), takeRow(t, 100, testPodA))
	r.NoError(err)
	r.NotEmpty(ev.Payload)
}

// TestDecRejectsNonDecimals pins the helper that replaced the panicking
// mustDec: nil for a missing optional field, an error for a broken one.
func TestDecRejectsNonDecimals(t *testing.T) {
	r := require.New(t)

	v, err := dec("12345")
	r.NoError(err)
	r.Equal("12345", v.String())

	_, err = dec("")
	r.Error(err, "an empty value is not a decimal")

	_, err = dec("twelve")
	r.Error(err, "a word is not a decimal")

	v, err = bigFromPtr(nil)
	r.NoError(err)
	r.Nil(v, "a missing optional field stays nil")

	_, err = bigFromPtr(strPtr("oops"))
	r.Error(err)
}

// strPtr is the small helper the optional-row-field fixtures need.
func strPtr(s string) *string { return &s }
