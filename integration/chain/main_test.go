//go:build integration

package integration_chain

import (
	"log"
	"os"
	"testing"

	"github.com/elishazesdev/irisscan/integration"
)

func TestMain(m *testing.M) {
	teardown, err := integration.Boot()
	if err != nil {
		log.Fatalf("integration/chain: boot: %v", err)
	}
	code := m.Run()
	teardown()
	os.Exit(code)
}
