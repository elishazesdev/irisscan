//go:build integration

package integration_chain

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/elishazesdev/irisscan/integration"
	"github.com/elishazesdev/irisscan/internal/api"

	"github.com/stretchr/testify/require"
)

func TestPodCardPage(t *testing.T) {
	r := require.New(t)

	runAnalyticsPipeline(t)
	srv := newWebTestServer(t)

	// the card itself
	rec := serve(srv, "/pods/"+knownPod)
	r.Equal(http.StatusOK, rec.Code, "body: %s", rec.Body.String())
	body := rec.Body.String()

	for _, want := range []string{
		"POD ·",            // header carries the address
		knownPod,           // the addressed pod (inside its own span)
		"META",             // passport + balances
		"SETTLEMENT",       // computed metrics
		"BOND REQUIREMENT", // a value only the analytics layer has
		"EVENTS",           // timeline
		"Repay",            // a real event of this pod
		"JOURNAL · ",       // postings
		"BALANCED",         // debit == credit on every posting
	} {
		r.Contains(body, want, "card page is missing %q", want)
	}
	r.Contains(body, `hx-sse:connect="/v1/stream?frame=rail"`,
		"the card joins the live zone for the rail only")
	r.NotContains(body, `id="registry-rows"`,
		"the overview islands must never reach the card page")
	r.NotContains(body, "POD NOT FOUND")

	// unknown pod
	miss := serve(srv, "/pods/0x0000000000000000000000000000000000000001")
	r.Equal(http.StatusNotFound, miss.Code)
	r.Contains(miss.Body.String(), "POD NOT FOUND")

	// malformed address
	bad := serve(srv, "/pods/not-an-address")
	r.Equal(http.StatusBadRequest, bad.Code)
	r.Contains(bad.Body.String(), "REQUEST REJECTED")
}

func newWebTestServer(t *testing.T) *api.Server {
	t.Helper()
	return api.New(integration.EnvChain.Store, nil, api.Config{
		ServerName: "irisscan-test",
		Mode:       string(api.ModeRelease),
		SecretKey:  "test-secret-key-0123456789abcdef0123456789abcdef",
		Tokens:     integration.GetEnvChain(t).Cfg.Tokens,
	}, integration.GetEnvChain(t).ChainID(), slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func serve(s *api.Server, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}
