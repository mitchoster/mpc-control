package main

// Tests for the Suite page: per-device status (S49/Console 1 Fader/Launchpad Pro) and the S49
// service start/stop/restart controls. Everything here runs against fakes — a fake /proc tree and
// a fake systemctl script — so it proves the Go logic, not the real device.

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

const suiteSeqFile = "testdata/seq-clients-suite.txt"

// ---- probes -------------------------------------------------------------------------------

func TestFindALSA(t *testing.T) {
	report := ReadPorts(suiteSeqFile)
	cases := []struct {
		substr  string
		present bool
		client  string
	}{
		{"S49MK2", true, "S49MK2"},
		{"s49mk2", true, "S49MK2"}, // case-insensitive
		{"Console 1 Fader", true, "Console 1 Fader"},
		{"Launchpad Pro", true, "Launchpad Pro MK3"},
		{"X-Touch", false, ""},
	}
	for _, c := range cases {
		got := findALSA(report, c.substr)
		if got.Present != c.present {
			t.Fatalf("findALSA(%q).Present = %v, want %v", c.substr, got.Present, c.present)
		}
		if c.present && got.Client != c.client {
			t.Fatalf("findALSA(%q).Client = %q, want %q", c.substr, got.Client, c.client)
		}
	}
}

func TestDeviceScriptFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"S49Probe.lua", "S49Probe.ini", "LaunchpadClips.lua", "notes.txt", "Console1FaderMk1.lua"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := deviceScriptFiles(dir, "s49"); len(got) != 2 || got[0] != "S49Probe.ini" || got[1] != "S49Probe.lua" {
		t.Fatalf("deviceScriptFiles s49 = %v", got)
	}
	if got := deviceScriptFiles(dir, "launchpad"); len(got) != 1 || got[0] != "LaunchpadClips.lua" {
		t.Fatalf("deviceScriptFiles launchpad = %v", got)
	}
	if got := deviceScriptFiles(dir, "nope"); len(got) != 0 {
		t.Fatalf("deviceScriptFiles nope = %v, want none", got)
	}
	if got := deviceScriptFiles(filepath.Join(dir, "missing"), ""); got != nil {
		t.Fatalf("deviceScriptFiles on a missing dir = %v, want nil", got)
	}
}

// fakeProc builds a /proc-shaped tree with the given pid -> comm map, plus a couple of entries
// that must be skipped without error (a non-numeric directory, a pid with no comm file).
func fakeProc(t *testing.T, comms map[int]string) string {
	t.Helper()
	root := t.TempDir()
	for pid, comm := range comms {
		dir := filepath.Join(root, strconv.Itoa(pid))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "comm"), []byte(comm+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "self"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "999999"), 0o755); err != nil { // pid dir, no comm
		t.Fatal(err)
	}
	return root
}

func TestProcessRunning(t *testing.T) {
	root := fakeProc(t, map[int]string{123: "s49bridge", 456: "init"})
	if ok, pid := processRunning(root, "s49bridge"); !ok || pid != 123 {
		t.Fatalf("processRunning s49bridge = %v,%d, want true,123", ok, pid)
	}
	if ok, _ := processRunning(root, "no-such-process"); ok {
		t.Fatal("processRunning found a process that was never planted")
	}
	if ok, _ := processRunning(filepath.Join(root, "missing"), "s49bridge"); ok {
		t.Fatal("processRunning on a missing root must report false, not panic")
	}
}

// ---- status ---------------------------------------------------------------------------------

// fakeSystemctl writes a tiny POSIX script standing in for systemctl: known (action, unit) pairs
// succeed with the output a real systemctl would print, everything else fails. activeState lets a
// test choose the is-active answer for s49bridge ("active", "inactive", ...).
func fakeSystemctl(t *testing.T, activeState, enabledState string, failAction string) string {
	t.Helper()
	script := `#!/bin/sh
case "$1 $2" in
  "is-active s49bridge") echo ` + activeState + `; [ "` + activeState + `" = "active" ] && exit 0 || exit 3 ;;
  "is-enabled s49bridge") echo ` + enabledState + `; [ "` + enabledState + `" = "enabled" ] && exit 0 || exit 1 ;;
  "` + failAction + ` s49bridge") echo "fail: ` + failAction + `" >&2; exit 1 ;;
  "start s49bridge"|"stop s49bridge"|"restart s49bridge") exit 0 ;;
  *) echo "unexpected call: $*" >&2; exit 2 ;;
esac
`
	path := filepath.Join(t.TempDir(), "fake-systemctl.sh")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func suiteTestConfig(t *testing.T) Config {
	t.Helper()
	cfg := newTestConfig(t)
	cfg.SystemctlCmd = fakeSystemctl(t, "active", "enabled", "none")
	cfg.ProcRoot = fakeProc(t, map[int]string{321: s49ProcessName})
	bin := filepath.Join(t.TempDir(), "s49bridge")
	if err := os.WriteFile(bin, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg.S49Binary = bin
	launcher := filepath.Join(t.TempDir(), "S49 Bridge")
	if err := os.MkdirAll(launcher, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg.S49LauncherDir = launcher
	return cfg
}

func TestCollectSuiteStatusHealthy(t *testing.T) {
	cfg := suiteTestConfig(t)
	seed(t, cfg, "")
	if res := Deploy(cfg, ""); !res.OK {
		t.Fatalf("setup: Deploy() failed: %+v", res)
	}
	if err := os.WriteFile(filepath.Join(cfg.DeviceDir, "S49Probe.lua"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	st := CollectSuiteStatus(cfg, suiteSeqFile)

	if !st.S49.ALSA.Present || st.S49.ALSA.Client != "S49MK2" {
		t.Fatalf("S49 ALSA = %+v", st.S49.ALSA)
	}
	if !st.S49.BridgeRunning || st.S49.BridgePID != 321 {
		t.Fatalf("S49 bridge process = running=%v pid=%d", st.S49.BridgeRunning, st.S49.BridgePID)
	}
	if !st.S49.BridgeBinaryPresent {
		t.Fatal("S49 bridge binary should be present")
	}
	if !st.S49.LauncherPresent {
		t.Fatal("S49 launcher folder should be present")
	}
	if st.S49.ServiceActive != "active" || st.S49.ServiceEnabled != "enabled" {
		t.Fatalf("S49 service state = active=%q enabled=%q", st.S49.ServiceActive, st.S49.ServiceEnabled)
	}
	if st.S49.Note != "" {
		t.Fatalf("a healthy S49 should carry no warning note, got %q", st.S49.Note)
	}
	if len(st.S49.DeviceScripts) != 1 || st.S49.DeviceScripts[0] != "S49Probe.lua" {
		t.Fatalf("S49 device scripts = %v", st.S49.DeviceScripts)
	}

	if !st.C1F.ALSA.Present {
		t.Fatal("C1F ALSA port should be present")
	}
	if !st.C1F.Deployed.Present {
		t.Fatalf("C1F should report deployed from seed(): %+v", st.C1F.Deployed)
	}

	if !st.LP.ALSA.Present {
		t.Fatal("Launchpad ALSA port should be present")
	}
	if st.LP.Note == "" {
		t.Fatal("no Launchpad script was seeded, Note should explain where the real one lives")
	}

	if len(st.Profiles) != len(roleProfiles) {
		t.Fatalf("Profiles = %d entries, want %d", len(st.Profiles), len(roleProfiles))
	}
}

func TestCollectSuiteStatusAbsent(t *testing.T) {
	cfg := newTestConfig(t) // no suite overrides: no S49 process, no launcher dir, systemctl missing
	cfg.SystemctlCmd = filepath.Join(t.TempDir(), "no-such-systemctl")

	st := CollectSuiteStatus(cfg, "testdata/seq-clients.txt") // the plain fixture has none of the suite devices

	if st.S49.ALSA.Present {
		t.Fatal("the plain fixture has no S49MK2 client")
	}
	if st.S49.BridgeRunning {
		t.Fatal("no process was planted")
	}
	if st.S49.ServiceActive != "unavailable" || st.S49.ServiceActiveError == "" {
		t.Fatalf("a missing systemctl should report unavailable with an error, got %+v", st.S49)
	}
	if st.S49.Note == "" {
		t.Fatal("neither the ALSA port nor the bridge process is up — Note should say so")
	}
	if st.C1F.ALSA.Present || st.LP.ALSA.Present {
		t.Fatal("the plain fixture has neither the C1F nor the Launchpad")
	}
}

func TestRoleProfilesCoverTheSuite(t *testing.T) {
	want := map[string]bool{"s49": false, "c1f": false, "lp": false, "controlapp": false}
	for _, p := range roleProfiles {
		if _, ok := want[p.ID]; !ok {
			t.Fatalf("unexpected profile id %q", p.ID)
		}
		want[p.ID] = true
		if p.Role == "" {
			t.Fatalf("profile %q has no role text", p.ID)
		}
	}
	for id, seen := range want {
		if !seen {
			t.Fatalf("no role profile for %q", id)
		}
	}
}

// ---- S49 service control ---------------------------------------------------------------------

func TestSuiteS49ServiceDryRunByDefault(t *testing.T) {
	cfg := suiteTestConfig(t)
	res, err := SuiteS49Service(cfg, SuiteServiceRequest{Action: "restart"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.DryRun || !res.OK {
		t.Fatalf("unconfirmed request must be a successful dry run, got %+v", res)
	}
	if len(res.Steps) != 1 || res.Steps[0].Step != "dry run" {
		t.Fatalf("dry run steps = %+v", res.Steps)
	}
	if res.Command == "" {
		t.Fatal("the dry run must still say what it would have run")
	}
}

func TestSuiteS49ServiceExecutesWhenConfirmed(t *testing.T) {
	cfg := suiteTestConfig(t)
	res, err := SuiteS49Service(cfg, SuiteServiceRequest{Action: "restart", Confirm: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.DryRun || !res.OK {
		t.Fatalf("confirmed restart should execute and succeed, got %+v", res)
	}
	if len(res.Steps) != 1 || !res.Steps[0].OK || res.Steps[0].Step != "restart" {
		t.Fatalf("executed steps = %+v", res.Steps)
	}
}

func TestSuiteS49ServiceReportsCommandFailure(t *testing.T) {
	cfg := suiteTestConfig(t)
	cfg.SystemctlCmd = fakeSystemctl(t, "active", "enabled", "stop")
	res, err := SuiteS49Service(cfg, SuiteServiceRequest{Action: "stop", Confirm: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.OK {
		t.Fatalf("a failing systemctl must not be reported ok: %+v", res)
	}
	if len(res.Steps) != 1 || res.Steps[0].OK {
		t.Fatalf("failed step = %+v", res.Steps)
	}
}

func TestSuiteS49ServiceRefusesUnknownAction(t *testing.T) {
	cfg := suiteTestConfig(t)
	_, err := SuiteS49Service(cfg, SuiteServiceRequest{Action: "reinstall", Confirm: true})
	if err == nil {
		t.Fatal("an unknown action must be refused before running anything")
	}
}

// ---- HTTP -----------------------------------------------------------------------------------

func newSuiteTestServer(t *testing.T, cfg Config) *httptest.Server {
	t.Helper()
	app := &server{cfg: cfg, seqFile: suiteSeqFile}
	srv := httptest.NewServer(app.handler())
	t.Cleanup(srv.Close)
	return srv
}

func TestSuiteStatusEndpoint(t *testing.T) {
	cfg := suiteTestConfig(t)
	seed(t, cfg, "")
	srv := newSuiteTestServer(t, cfg)

	res, body := do(t, "GET", srv.URL+"/api/suite/status", "")
	if res.StatusCode != 200 {
		t.Fatalf("GET /api/suite/status = %d: %s", res.StatusCode, body)
	}
	var st SuiteStatus
	if err := json.Unmarshal(body, &st); err != nil {
		t.Fatal(err)
	}
	if !st.S49.ALSA.Present || !st.C1F.ALSA.Present || !st.LP.ALSA.Present {
		t.Fatalf("suite status over HTTP missed a device: %s", body)
	}
	if res, _ := do(t, "POST", srv.URL+"/api/suite/status", ""); res.StatusCode != 405 {
		t.Fatalf("POST /api/suite/status = %d, want 405", res.StatusCode)
	}
}

func TestSuiteProfilesEndpoint(t *testing.T) {
	srv := newSuiteTestServer(t, newTestConfig(t))
	res, body := do(t, "GET", srv.URL+"/api/suite/profiles", "")
	if res.StatusCode != 200 {
		t.Fatalf("GET /api/suite/profiles = %d: %s", res.StatusCode, body)
	}
	var out struct {
		Profiles []RoleProfile `json:"profiles"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Profiles) != len(roleProfiles) {
		t.Fatalf("profiles over HTTP = %d, want %d", len(out.Profiles), len(roleProfiles))
	}
}

func TestSuiteServiceEndpoint(t *testing.T) {
	cfg := suiteTestConfig(t)
	srv := newSuiteTestServer(t, cfg)

	// No body at all: readBody refuses ("empty body"), same as every other write endpoint.
	if res, _ := do(t, "POST", srv.URL+"/api/suite/s49/service", ""); res.StatusCode != 400 {
		t.Fatalf("POST with no body = %d, want 400", res.StatusCode)
	}

	res, body := do(t, "POST", srv.URL+"/api/suite/s49/service", `{"action":"restart"}`)
	if res.StatusCode != 200 {
		t.Fatalf("dry-run restart = %d: %s", res.StatusCode, body)
	}
	var result SuiteServiceResult
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	if !result.DryRun {
		t.Fatalf("default request must be a dry run: %s", body)
	}

	res, body = do(t, "POST", srv.URL+"/api/suite/s49/service", `{"action":"restart","confirm":true}`)
	if res.StatusCode != 200 {
		t.Fatalf("confirmed restart = %d: %s", res.StatusCode, body)
	}
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	if result.DryRun || !result.OK {
		t.Fatalf("confirmed restart result: %s", body)
	}

	if res, body := do(t, "POST", srv.URL+"/api/suite/s49/service", `{"action":"nope","confirm":true}`); res.StatusCode != 400 {
		t.Fatalf("unknown action = %d, want 400: %s", res.StatusCode, body)
	}
	if res, _ := do(t, "GET", srv.URL+"/api/suite/s49/service", ""); res.StatusCode != 405 {
		t.Fatalf("GET /api/suite/s49/service = %d, want 405", res.StatusCode)
	}
}
