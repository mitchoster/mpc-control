package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var testSalt = []byte("0123456789abcdefghijklmnopqrstuvwxyz") // exactly 36 bytes, test-only

func newTestConfig(t *testing.T) Config {
	t.Helper()
	root := t.TempDir()
	cfg := Config{
		ConfigDir:  filepath.Join(root, "config"),
		DeviceDir:  filepath.Join(root, "devices"),
		RestartCmd: []string{"true"}, // stands in for `systemctl restart acvs`
	}
	cfg.PasswdPath = filepath.Join(cfg.ConfigDir, "passwd")
	for _, dir := range []string{cfg.ConfigDir, cfg.DeviceDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return cfg
}

func seed(t *testing.T, cfg Config, mapping string) {
	t.Helper()
	if err := os.WriteFile(cfg.SaltPath(), append(testSalt, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if mapping == "" {
		data, err := os.ReadFile("testdata/console1fader-mk1.json")
		if err != nil {
			t.Fatal(err)
		}
		mapping = string(data)
	}
	if err := os.WriteFile(cfg.MappingPath(), []byte(mapping), 0o644); err != nil {
		t.Fatal(err)
	}
}

func stepNamed(t *testing.T, res DeployResult, name string) Step {
	t.Helper()
	for _, s := range res.Steps {
		if s.Step == name {
			return s
		}
	}
	t.Fatalf("no step %q in %+v", name, res.Steps)
	return Step{}
}

func TestDeployEndToEnd(t *testing.T) {
	cfg := newTestConfig(t)
	seed(t, cfg, "")

	res := Deploy(cfg, "")
	if !res.OK {
		body, _ := json.MarshalIndent(res.Steps, "", "  ")
		t.Fatalf("deploy failed:\n%s", body)
	}
	if !res.Restarted {
		t.Fatalf("restart step did not run")
	}
	luaPath := filepath.Join(cfg.DeviceDir, "Console1FaderMk1.lua")
	iniPath := filepath.Join(cfg.DeviceDir, "Console1FaderMk1.ini")

	luaBytes, err := os.ReadFile(luaPath)
	if err != nil {
		t.Fatal(err)
	}
	iniBytes, err := os.ReadFile(iniPath)
	if err != nil {
		t.Fatal(err)
	}
	golden, err := os.ReadFile("testdata/Console1FaderMk1.lua")
	if err != nil {
		t.Fatal(err)
	}
	// The only header field that depends on where the mapping came from is its file name: the app
	// always reads mapping.json, while the golden file was generated from controls/console1fader-mk1.json.
	wantLua := strings.Replace(string(golden), "-- mapping: console1fader-mk1.json", "-- mapping: mapping.json", 1)
	if string(luaBytes) != wantLua {
		t.Fatalf("deployed lua differs from the gen.py golden file")
	}

	sum := sha256.Sum256(append(append([]byte{}, luaBytes...), testSalt...))
	want := hex.EncodeToString(sum[:])
	if got := checksumFromIni(string(iniBytes)); got != want {
		t.Fatalf("deployed checksum %s does not match sha256(lua||salt) %s", got, want)
	}
	if got := iniValue(string(iniBytes), "script"); got != "Console1FaderMk1.lua" {
		t.Fatalf("ini points at %q", got)
	}
	if res.Checksum != want {
		t.Fatalf("result reports checksum %s, want %s", res.Checksum, want)
	}
}

func TestDeployWithoutSaltFailsAndWritesNothing(t *testing.T) {
	cfg := newTestConfig(t)
	if err := os.WriteFile(cfg.MappingPath(), []byte(`{"name":"X"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	res := Deploy(cfg, "")
	if res.OK {
		t.Fatalf("deploy without a salt must fail")
	}
	saltStep := stepNamed(t, res, "read salt")
	if saltStep.OK || !strings.Contains(saltStep.Detail, "never invents") {
		t.Fatalf("salt step should explain the refusal, got %+v", saltStep)
	}
	entries, _ := os.ReadDir(cfg.DeviceDir)
	if len(entries) != 0 {
		t.Fatalf("nothing may be written without a salt, found %d files", len(entries))
	}
}

func TestDeployRefusesInvalidMapping(t *testing.T) {
	cfg := newTestConfig(t)
	seed(t, cfg, `{"name":"X","device":"D","manufacturer":"M","input":"I","output":"O","channel":0,
		"controls":[{"id":"a","type":"cc","numbers":[1],"action":"track_send"}]}`) // track_send without arg
	res := Deploy(cfg, "")
	if res.OK {
		t.Fatalf("deploy accepted an invalid mapping")
	}
	if s := stepNamed(t, res, "validate mapping"); s.OK {
		t.Fatalf("validate step should have failed: %+v", s)
	}
	entries, _ := os.ReadDir(cfg.DeviceDir)
	if len(entries) != 0 {
		t.Fatalf("invalid mapping must not reach the device folder, found %d files", len(entries))
	}
}

func TestDeployKeepsBackupOfPreviousFiles(t *testing.T) {
	cfg := newTestConfig(t)
	seed(t, cfg, "")
	if res := Deploy(cfg, ""); !res.OK {
		t.Fatalf("first deploy failed")
	}
	luaPath := filepath.Join(cfg.DeviceDir, "Console1FaderMk1.lua")
	if err := os.WriteFile(luaPath, []byte("-- old script\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if res := Deploy(cfg, ""); !res.OK {
		t.Fatalf("second deploy failed")
	}
	backup, err := os.ReadFile(luaPath + ".bak")
	if err != nil || string(backup) != "-- old script\n" {
		t.Fatalf("previous lua not kept as .bak: %q %v", string(backup), err)
	}
}

func TestDeployWithoutRestartCommand(t *testing.T) {
	cfg := newTestConfig(t)
	cfg.RestartCmd = nil // -restart ""
	seed(t, cfg, "")
	res := Deploy(cfg, "")
	if !res.OK || res.Restarted {
		t.Fatalf("deploy without a restart command should still succeed: %+v", res)
	}
	if s := stepNamed(t, res, "restart acvs"); !s.Skipped {
		t.Fatalf("restart step should be skipped, got %+v", s)
	}
}

func TestSaveMappingValidatesAndKeepsBackup(t *testing.T) {
	cfg := newTestConfig(t)
	good, err := os.ReadFile("testdata/console1fader-mk1.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveMapping(cfg, good); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cfg.BackupPath()); !os.IsNotExist(err) {
		t.Fatalf("first save must not create a backup")
	}
	bad := []byte(`{"name":"X","device":"D","manufacturer":"M","input":"I","output":"O","channel":0,
		"controls":[{"id":"a","type":"cc","numbers":[1],"action":"nope"}]}`)
	if err := SaveMapping(cfg, bad); err == nil {
		t.Fatalf("invalid mapping was saved")
	}
	current, _ := os.ReadFile(cfg.MappingPath())
	if string(current) != string(good) {
		t.Fatalf("a rejected save must leave mapping.json untouched")
	}
	if err := SaveMapping(cfg, []byte(`{"name":"Y"`)); err == nil {
		t.Fatalf("broken JSON was saved")
	}
	second, _ := os.ReadFile("testdata/console1fader-mk1.json")
	second = []byte(strings.Replace(string(second), "Console1FaderMk1", "Console1FaderMk2", 1))
	if err := SaveMapping(cfg, second); err != nil {
		t.Fatal(err)
	}
	backup, err := os.ReadFile(cfg.BackupPath())
	if err != nil || string(backup) != string(good) {
		t.Fatalf("previous mapping.json not kept as .bak")
	}
}

func TestDeployedStateDetectsDrift(t *testing.T) {
	cfg := newTestConfig(t)
	seed(t, cfg, "")
	if state := deployedState(cfg); state.Present || state.UpToDate {
		t.Fatalf("nothing deployed yet, got %+v", state)
	}
	if res := Deploy(cfg, ""); !res.OK {
		t.Fatalf("deploy failed")
	}
	if state := deployedState(cfg); !state.UpToDate {
		t.Fatalf("fresh deploy should be up to date, got %+v", state)
	}
	luaPath := filepath.Join(cfg.DeviceDir, "Console1FaderMk1.lua")
	if err := os.WriteFile(luaPath, []byte("-- tampered\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if state := deployedState(cfg); state.UpToDate {
		t.Fatalf("a changed device script must read as stale")
	}
}
