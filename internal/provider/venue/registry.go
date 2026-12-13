package venue

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/elishazesdev/irisscan/internal/config"
	irisabi "github.com/elishazesdev/irisscan/internal/provider/abi/iris-core-abi"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

// adapterABIByVenue is the ONLY place in the codebase where a venue name is
// matched against a string. Venues that share an adapter are aliases of the
// same embedded file (aave_v3 and sparklend both run the Aave V3 adapter).
// Call sites resolve the ABI through AdapterABIFile/NewRegistry instead of
// comparing names, so adding a venue never means touching worker.go or
// healthcheck.go again.
var adapterABIByVenue = map[string]string{
	"aave_v3":     "AaveV3Adapter.abi.json",
	"sparklend":   "AaveV3Adapter.abi.json",
	"morpho_blue": "MorphoBlueAdapter.abi.json",
}

// LoadABI reads and parses an embedded iris-core ABI file. It is the single
// ABI loader of the service: the worker, -health-check and the registry all
// go through it instead of each keeping its own ReadFile+abi.JSON pair.
func LoadABI(name string) (abi.ABI, error) {
	raw, err := irisabi.ABIFiles.ReadFile(name)
	if err != nil {
		return abi.ABI{}, fmt.Errorf("read embedded %s: %w", name, err)
	}
	parsed, err := abi.JSON(bytes.NewReader(raw))
	if err != nil {
		return abi.ABI{}, fmt.Errorf("parse %s: %w", name, err)
	}
	return parsed, nil
}

// AdapterABIFile resolves the embedded adapter ABI file of a config venue.
func AdapterABIFile(venueName string) (string, error) {
	if file, ok := adapterABIByVenue[venueName]; ok {
		return file, nil
	}
	convention := adapterABIName(venueName)
	if _, err := irisabi.ABIFiles.ReadFile(convention); err == nil {
		return convention, nil
	}
	return "", fmt.Errorf("venue %q: no adapter ABI (not in the registry and no embedded %q)",
		venueName, convention)
}

// adapterABIName builds the conventional adapter ABI file name of a venue:
// snake_case venue name -> CamelCase + "Adapter.abi.json".
func adapterABIName(venueName string) string {
	var b strings.Builder
	for _, part := range strings.Split(venueName, "_") {
		if part == "" {
			continue
		}
		r := []rune(part)
		b.WriteString(strings.ToUpper(string(r[0])))
		b.WriteString(string(r[1:]))
	}
	b.WriteString("Adapter.abi.json")
	return b.String()
}

// Venue is one configured lending venue: its id, adapter address and the
// parsed adapter ABI. Addresses come from config.VenueConfig only — the
// package never hardcodes one.
type Venue struct {
	ID      uint8
	Name    string
	Adapter common.Address
	Market  common.Address
	ABI     abi.ABI
}

// Registry resolves venues and the iris-core ABIs in one place.
type Registry struct {
	irisABI abi.ABI
	blmABI  abi.ABI
	byID    map[uint8]Venue
	all     []Venue
}

func NewRegistry(venues []config.VenueConfig) (*Registry, error) {
	irisABI, err := LoadABI("Iris.abi.json")
	if err != nil {
		return nil, err
	}
	blmABI, err := LoadABI("Blm.abi.json")
	if err != nil {
		return nil, err
	}

	r := &Registry{
		irisABI: irisABI,
		blmABI:  blmABI,
		byID:    make(map[uint8]Venue, len(venues)),
	}
	for _, v := range venues {
		if v.Adapter == "" {
			return nil, fmt.Errorf("venue %q (id %d): adapter address is empty", v.Name, v.ID)
		}
		if _, dup := r.byID[v.ID]; dup {
			return nil, fmt.Errorf("venue id %d is configured twice", v.ID)
		}
		file, err := AdapterABIFile(v.Name)
		if err != nil {
			return nil, err
		}
		adapterABI, err := LoadABI(file)
		if err != nil {
			return nil, fmt.Errorf("venue %q (id %d): %w", v.Name, v.ID, err)
		}
		ven := Venue{
			ID:      v.ID,
			Name:    v.Name,
			Adapter: common.HexToAddress(v.Adapter),
			Market:  common.HexToAddress(v.Market),
			ABI:     adapterABI,
		}
		r.byID[v.ID] = ven
		r.all = append(r.all, ven)
	}
	return r, nil
}

// ByID resolves a venue by its id (the id stored on the pod row, or the one
// read from the on-chain position).
func (r *Registry) ByID(id uint8) (Venue, bool) {
	v, ok := r.byID[id]
	return v, ok
}

// VenueOf resolves the venue of a stored pod row through its venue_id, with
// the two failure reasons (empty column, unknown id) already distinguished.
func (r *Registry) VenueOf(row models.PodUpsert) (Venue, error) {
	if row.VenueID == nil {
		return Venue{}, fmt.Errorf("pod %s: venue_id is empty in the db", row.Pod)
	}
	v, ok := r.byID[uint8(*row.VenueID)]
	if !ok {
		return Venue{}, fmt.Errorf("venue id %d is not in the config", *row.VenueID)
	}
	return v, nil
}

// All returns the configured venues in config order.
func (r *Registry) All() []Venue { return r.all }

// IrisABI returns the parsed Iris ABI (loaded once by NewRegistry).
func (r *Registry) IrisABI() abi.ABI { return r.irisABI }

// BlmABI returns the parsed Blm ABI (loaded once by NewRegistry).
func (r *Registry) BlmABI() abi.ABI { return r.blmABI }
