package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/elishazesdev/irisscan/internal/buildinfo"
)

// TestStatusCarriesBuildStamp: /v1/status must expose version/git_sha/built_at
// so a JSON capture is attributable to a build. The values have to be the very
// ones the page footer prints (buildinfo.Line).
func TestStatusCarriesBuildStamp(t *testing.T) {
	srv := newTestServer(&mockStore{}, nil, Config{})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/status", nil)
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Version string `json:"version"`
		GitSHA  string `json:"git_sha"`
		BuiltAt string `json:"built_at"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	ver, sha, at := buildinfo.Stamp()
	if got.Version != ver || got.GitSHA != sha || got.BuiltAt != at {
		t.Fatalf("stamp = %+v, want version=%q git_sha=%q built_at=%q", got, ver, sha, at)
	}
	if got.Version == "" || got.GitSHA == "" || got.BuiltAt == "" {
		t.Fatalf("empty stamp field: %+v", got)
	}
}
