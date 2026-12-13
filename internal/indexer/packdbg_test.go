package indexer

import (
	"bytes"
	"math/big"
	"testing"

	irisabi "github.com/elishazesdev/irisscan/internal/provider/abi/iris-core-abi"

	"github.com/elishazesdev/irisscan/internal/provider/multicall"

	"github.com/ethereum/go-ethereum/accounts/abi"
)

type packPosTuple struct {
	Collateral      *big.Int
	Debt            *big.Int
	Bond            *big.Int
	BondRequirement *big.Int
	CollateralIndex *big.Int
	DebtIndex       *big.Int
	FixedLeg        *big.Int
	FloatingLeg     *big.Int
	Surplus         *big.Int
	LastUpdate      uint32
	VenueId         uint8
	Data            []byte
}

func TestAbiPackDecodeFieldNames(t *testing.T) {
	raw, err := irisabi.ABIFiles.ReadFile("Iris.abi.json")
	if err != nil {
		t.Fatal(err)
	}
	a, err := abi.JSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	m := a.Methods["getPosition"]

	packed, err := m.Outputs.Pack(packPosTuple{
		Collateral: big.NewInt(1), Debt: big.NewInt(2), Bond: big.NewInt(3),
		BondRequirement: big.NewInt(4), CollateralIndex: big.NewInt(5),
		DebtIndex: big.NewInt(6), FixedLeg: big.NewInt(7), FloatingLeg: big.NewInt(8),
		Surplus: big.NewInt(9), LastUpdate: 42, VenueId: 7,
	})
	if err != nil {
		t.Fatalf("pack: %v", err)
	}

	got, err := multicall.DecodeResult[healthPosition](a, "getPosition", multicall.Result{Success: true, Data: packed})
	if err != nil {
		t.Fatalf("DecodeResult: %v", err)
	}
	if got.VenueID != 7 {
		t.Errorf("venueId = %d, want 7 (decode в структуру с полем VenueID)", got.VenueID)
	}
	if got.LastUpdate != 42 || got.Debt.Cmp(big.NewInt(2)) != 0 {
		t.Errorf("fields = %d/%s, want 42/2", got.LastUpdate, got.Debt)
	}
}
