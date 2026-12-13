package ledger

import (
	"errors"
	"testing"
)

func validChart() Chart {
	return Chart{
		{Code: "cash", Name: "Cash", Type: TypeAsset},
		{Code: "debt", Name: "Debt", Type: TypeLiability},
		{Code: "capital", Name: "Capital", Type: TypeEquity},
		{Code: "expense", Name: "Expense", Type: TypeEquity, AllowNegative: true},
	}
}

func TestChartValidate(t *testing.T) {
	tests := []struct {
		name  string
		chart Chart
		want  error
	}{
		{"empty chart", Chart{}, ErrEmptyChart},
		{"empty code", Chart{{Name: "x", Type: TypeAsset}}, ErrEmptyAccountCode},
		{"duplicate code", Chart{
			{Code: "a", Type: TypeAsset},
			{Code: "a", Type: TypeLiability},
		}, ErrDuplicateAccountCode},
		{"unknown type", Chart{{Code: "a", Type: "REVENUE"}}, ErrUnknownAccountType},
		{"valid", validChart(), nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.chart.Validate()
			if !errors.Is(err, tt.want) {
				t.Fatalf("Validate() = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestNewRejectsInvalidChart(t *testing.T) {
	if _, err := New(Chart{}); !errors.Is(err, ErrEmptyChart) {
		t.Fatalf("New(empty) = %v, want %v", err, ErrEmptyChart)
	}
	chart := Chart{{Code: "a", Type: TypeAsset}, {Code: "a", Type: TypeAsset}}
	if _, err := New(chart); !errors.Is(err, ErrDuplicateAccountCode) {
		t.Fatalf("New(dup) = %v, want %v", err, ErrDuplicateAccountCode)
	}
}

// New must copy the chart, so a caller mutating its slice afterwards cannot
// corrupt the engine.
func TestNewCopiesChart(t *testing.T) {
	chart := validChart()
	e, err := New(chart)
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}
	chart[0].Code = "mutated"
	chart = append(chart, AccountSpec{Code: "extra", Type: TypeAsset})

	got := e.Accounts()
	if len(got) != 4 || got[0].Code != "cash" {
		t.Fatalf("engine chart changed after caller mutation: %+v", got)
	}
}
