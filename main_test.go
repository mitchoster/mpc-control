package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func newTestServer(t *testing.T) (*httptest.Server, Config) {
	t.Helper()
	cfg := newTestConfig(t)
	app := &server{cfg: cfg, seqFile: "testdata/seq-clients.txt"}
	srv := httptest.NewServer(app.handler())
	t.Cleanup(srv.Close)
	return srv, cfg
}

func do(t *testing.T, method, url string, body string) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, data
}

func TestIndexServesEmbeddedUI(t *testing.T) {
	srv, _ := newTestServer(t)
	res, body := do(t, "GET", srv.URL+"/", "")
	if res.StatusCode != 200 {
		t.Fatalf("GET / = %d", res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("GET / content-type = %q", ct)
	}
	for _, want := range []string{"MPC Control", "/api/ports", "/api/deploy", "/api/status",
		"/api/controller", "/api/learn", `data-tab="controller"`, "Advanced"} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("page does not mention %q", want)
		}
	}
	if res, _ := do(t, "GET", srv.URL+"/nope", ""); res.StatusCode != 404 {
		t.Fatalf("unknown path = %d, want 404", res.StatusCode)
	}
}

func TestPortsEndpoint(t *testing.T) {
	srv, _ := newTestServer(t)
	res, body := do(t, "GET", srv.URL+"/api/ports", "")
	if res.StatusCode != 200 {
		t.Fatalf("GET /api/ports = %d", res.StatusCode)
	}
	var report PortsReport
	if err := json.Unmarshal(body, &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Clients) != 4 || report.In != 12 || report.Out != 11 {
		t.Fatalf("unexpected ports report: %+v", report)
	}
}

func TestMappingRoundTripAndValidation(t *testing.T) {
	srv, cfg := newTestServer(t)
	example, err := os.ReadFile("testdata/console1fader-mk1.json")
	if err != nil {
		t.Fatal(err)
	}

	if res, _ := do(t, "GET", srv.URL+"/api/mapping", ""); res.StatusCode != 404 {
		t.Fatalf("GET mapping before it exists = %d, want 404", res.StatusCode)
	}
	if res, body := do(t, "PUT", srv.URL+"/api/mapping", string(example)); res.StatusCode != 200 {
		t.Fatalf("PUT mapping = %d: %s", res.StatusCode, body)
	}
	if _, err := os.Stat(cfg.MappingPath()); err != nil {
		t.Fatalf("mapping.json not written: %v", err)
	}

	res, body := do(t, "GET", srv.URL+"/api/mapping", "")
	if res.StatusCode != 200 || !json.Valid(body) {
		t.Fatalf("GET mapping = %d, body valid json: %v", res.StatusCode, json.Valid(body))
	}
	var round map[string]any
	if err := json.Unmarshal(body, &round); err != nil {
		t.Fatal(err)
	}
	if round["name"] != "Console1FaderMk1" {
		t.Fatalf("mapping round-trip changed the name: %v", round["name"])
	}

	bad := `{"name":"X","device":"D","manufacturer":"M","input":"I","output":"O","channel":0,"controls":[{"id":"a","type":"cc","numbers":[1],"action":"track_send"}]}`
	if res, body := do(t, "PUT", srv.URL+"/api/mapping", bad); res.StatusCode != 400 {
		t.Fatalf("invalid mapping PUT = %d, want 400: %s", res.StatusCode, body)
	}
	if res, _ := do(t, "POST", srv.URL+"/api/mapping/validate", bad); res.StatusCode != 400 {
		t.Fatalf("invalid mapping validate = %d, want 400", res.StatusCode)
	}
	if res, _ := do(t, "POST", srv.URL+"/api/mapping/validate", string(example)); res.StatusCode != 200 {
		t.Fatalf("valid mapping validate = %d, want 200", res.StatusCode)
	}
	if res, _ := do(t, "POST", srv.URL+"/api/mapping", string(example)); res.StatusCode != 405 {
		t.Fatalf("POST /api/mapping = %d, want 405 (PUT only)", res.StatusCode)
	}
	if res, _ := do(t, "GET", srv.URL+"/api/mapping/example", ""); res.StatusCode != 200 {
		t.Fatalf("GET example = %d", res.StatusCode)
	}
}

func TestDeployEndpointReportsSteps(t *testing.T) {
	srv, cfg := newTestServer(t)
	seed(t, cfg, "")

	res, body := do(t, "POST", srv.URL+"/api/deploy", "")
	if res.StatusCode != 200 {
		t.Fatalf("deploy = %d: %s", res.StatusCode, body)
	}
	var result DeployResult
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	if !result.OK || !result.Restarted || len(result.Steps) == 0 {
		t.Fatalf("unexpected deploy result: %s", body)
	}
	if result.Lua == "" || result.Ini == "" || result.Checksum == "" {
		t.Fatalf("deploy result must name both files and the checksum: %s", body)
	}
	if res, _ := do(t, "GET", srv.URL+"/api/deploy", ""); res.StatusCode != 405 {
		t.Fatalf("GET /api/deploy = %d, want 405", res.StatusCode)
	}
}

func TestDeployEndpointFailsWithoutSalt(t *testing.T) {
	srv, cfg := newTestServer(t)
	example, _ := os.ReadFile("testdata/console1fader-mk1.json")
	if err := os.WriteFile(cfg.MappingPath(), example, 0o644); err != nil {
		t.Fatal(err)
	}
	res, body := do(t, "POST", srv.URL+"/api/deploy", "")
	if res.StatusCode != 500 {
		t.Fatalf("deploy without salt = %d, want 500: %s", res.StatusCode, body)
	}
	var result DeployResult
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	if result.OK {
		t.Fatalf("deploy without salt must not report ok: %s", body)
	}
	if !strings.Contains(string(body), "never invents") {
		t.Fatalf("error should explain the missing salt: %s", body)
	}
}

func TestStatusEndpoint(t *testing.T) {
	srv, _ := newTestServer(t)
	res, body := do(t, "GET", srv.URL+"/api/status", "")
	if res.StatusCode != 200 {
		t.Fatalf("status = %d: %s", res.StatusCode, body)
	}
	var status Status
	if err := json.Unmarshal(body, &status); err != nil {
		t.Fatal(err)
	}
	if status.ACVS == "" {
		t.Fatalf("status must report acvs: %s", body)
	}
	if status.Mapping.Found {
		t.Fatalf("no mapping written yet, but status says found")
	}
	if status.Salt.Found {
		t.Fatalf("a fresh config dir has no salt")
	}
}

func TestAuthGate(t *testing.T) {
	srv, cfg := newTestServer(t)
	if err := os.WriteFile(cfg.PasswdPath, []byte("# user:secret or user:sha256:<hex>\nadmin:secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if res, _ := do(t, "GET", srv.URL+"/api/status", ""); res.StatusCode != 401 {
		t.Fatalf("unauthenticated status = %d, want 401", res.StatusCode)
	}
	req, _ := http.NewRequest("GET", srv.URL+"/api/status", nil)
	req.SetBasicAuth("admin", "secret")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("authenticated status = %d, want 200", res.StatusCode)
	}
	req.SetBasicAuth("admin", "wrong")
	res, _ = http.DefaultClient.Do(req)
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("wrong password = %d, want 401", res.StatusCode)
	}

	// sha256: form, no plaintext on disk.
	hash := sha256Hex("secret2")
	if err := os.WriteFile(cfg.PasswdPath, []byte("admin:sha256:"+hash+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth("admin", "secret2")
	res, _ = http.DefaultClient.Do(req)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("sha256 password = %d, want 200", res.StatusCode)
	}
	// Removing the file turns auth off again without a restart.
	os.Remove(cfg.PasswdPath)
	if res, _ := do(t, "GET", srv.URL+"/api/status", ""); res.StatusCode != 200 {
		t.Fatalf("no password file should mean no auth, got %d", res.StatusCode)
	}
}

func TestConfigAndActionsEndpoints(t *testing.T) {
	srv, _ := newTestServer(t)
	_, body := do(t, "GET", srv.URL+"/api/config", "")
	var cfg map[string]any
	if err := json.Unmarshal(body, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg["version"] != version || cfg["auth"] != false {
		t.Fatalf("unexpected config payload: %s", body)
	}
	_, body = do(t, "GET", srv.URL+"/api/actions", "")
	var actions struct{ Actions []map[string]any }
	if err := json.Unmarshal(body, &actions); err != nil {
		t.Fatal(err)
	}
	if len(actions.Actions) != len(actionDocs) {
		t.Fatalf("expected %d actions, got %d", len(actionDocs), len(actions.Actions))
	}
	// The editor needs to know which actions take an argument, and of which kind.
	argKinds := map[string]string{}
	for _, a := range actions.Actions {
		name, _ := a["name"].(string)
		kind, _ := a["arg"].(string)
		argKinds[name] = kind
	}
	if argKinds["track_send"] != "send" || argKinds["set_layer"] != "layer" || argKinds["track_mute"] != "" {
		t.Fatalf("action arg metadata is wrong: %v", argKinds)
	}
	if filepath.Dir(cfg["mapping"].(string)) == "" {
		t.Fatalf("config must expose the mapping path")
	}
}
