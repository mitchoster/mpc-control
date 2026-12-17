package main

// The X-Touch One deploy is a region merge, and that is the risky part: a wrong merge silently
// rewrites the display or motor code, and a stale checksum makes MPC drop the script with no log
// line. These tests pin the whole contract.

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

const (
	xtMappingFile = "controls/xtouchone.json"
	xtScriptFile  = "../VST/XTouch Map/xtouch/XTouchOne.lua"
	xtFixtureFile = "testdata/xtouchone-fixture.lua"
	xtIniScript   = "XTouchOne.ini"
)

func readXTMapping(t *testing.T) *Value {
	t.Helper()
	data, err := os.ReadFile(xtMappingFile)
	if err != nil {
		t.Fatal(err)
	}
	mapping, err := DecodeJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	return mapping
}

func xtController(t *testing.T) *Controller {
	t.Helper()
	c, ok := controllerByID("xt")
	if !ok {
		t.Fatal("no xt controller registered")
	}
	return c
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// markerRegion returns the bytes from the BEGIN line through the END line, line endings included.
func markerRegion(t *testing.T, source string) string {
	t.Helper()
	begin, end, err := findButtonMarkers(source)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(splitLinesKeepEnds(source)[begin:end+1], "")
}

var actionRow = regexp.MustCompile(`^\s*\[(\d+)\] = "([^"]+)",\s*$`)

func parseActionTable(text string) map[int]string {
	table := map[int]string{}
	for _, line := range strings.Split(text, "\n") {
		if m := actionRow.FindStringSubmatch(line); m != nil {
			cc, _ := strconvAtoi(m[1])
			table[cc] = m[2]
		}
	}
	return table
}

func strconvAtoi(s string) (int, bool) {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + int(r-'0')
	}
	return n, true
}

// TestButtonRegionReplacementKeepsEverythingOutside is the core promise: only the marked table
// changes, and the table is exactly what the mapping says.
func TestButtonRegionReplacementKeepsEverythingOutside(t *testing.T) {
	source := readFile(t, xtFixtureFile)
	entries, err := buttonMapEntries(readXTMapping(t), xtMappingFile)
	if err != nil {
		t.Fatal(err)
	}
	region := renderButtonRegion(entries)
	got, err := replaceButtonRegion(source, region)
	if err != nil {
		t.Fatal(err)
	}

	begin, end, _ := findButtonMarkers(source)
	lines := splitLinesKeepEnds(source)
	prefix := strings.Join(lines[:begin], "")
	suffix := strings.Join(lines[end+1:], "")
	if !strings.HasPrefix(got, prefix) {
		t.Fatalf("bytes before the BEGIN marker changed:\n got: %q\nwant: %q", head(got), head(prefix))
	}
	if !strings.HasSuffix(got, suffix) {
		t.Fatalf("bytes after the END marker changed:\n got: %q\nwant: %q", tail(got), tail(suffix))
	}
	middle := got[len(prefix) : len(got)-len(suffix)]
	if middle != region {
		t.Fatalf("replaced region differs:\n got:\n%s\nwant:\n%s", middle, region)
	}

	// The table in the file is the table in the mapping, sorted by CC.
	table := parseActionTable(middle)
	if len(table) != len(entries) {
		t.Fatalf("region holds %d entries, mapping says %d", len(table), len(entries))
	}
	for _, e := range entries {
		if table[e.CC] != e.Control {
			t.Fatalf("cc %d is %q in the region, %q in the mapping", e.CC, table[e.CC], e.Control)
		}
	}

	// Deploying the same mapping twice must not change a byte.
	again, err := replaceButtonRegion(got, region)
	if err != nil {
		t.Fatal(err)
	}
	if again != got {
		t.Fatalf("a second merge changed the file")
	}
}

func head(s string) string {
	if len(s) > 120 {
		return s[:120]
	}
	return s
}

func tail(s string) string {
	if len(s) > 120 {
		return s[len(s)-120:]
	}
	return s
}

// TestButtonRegionRefusesBadScripts: every ambiguity is a refusal, because guessing means rewriting
// part of the hand-written display or motor code.
func TestButtonRegionRefusesBadScripts(t *testing.T) {
	fixture := readFile(t, xtFixtureFile)
	region := renderButtonRegion([]ButtonEntry{{CC: 7, Control: "undo"}})
	cases := map[string]string{
		"no markers at all": strings.Replace(strings.Replace(fixture,
			buttonMapBegin+"\n", "", 1), buttonMapEnd+"\n", "", 1),
		"begin only":       strings.Replace(fixture, buttonMapEnd+"\n", "", 1),
		"end only":         strings.Replace(fixture, buttonMapBegin+"\n", "", 1),
		"begin twice":      strings.Replace(fixture, buttonMapBegin+"\n", buttonMapBegin+"\n"+buttonMapBegin+"\n", 1),
		"end twice":        strings.Replace(fixture, buttonMapEnd+"\n", buttonMapEnd+"\n"+buttonMapEnd+"\n", 1),
		"end before begin": buttonMapEnd + "\n" + buttonMapBegin + "\n",
		"empty file":       "",
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := replaceButtonRegion(source, region); err == nil {
				t.Fatalf("rewrote a script with bad markers")
			}
		})
	}
	// The messages must name the marker so the refusal is actionable.
	_, err := replaceButtonRegion(fixture, region)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := replaceButtonRegion("local ACTION = {}\n", region); err == nil ||
		!strings.Contains(err.Error(), "MPC-CONTROL BUTTON MAP") {
		t.Fatalf("a missing marker must name it, got %v", err)
	}
}

// seedXT creates the config dir with the salt and mapping-xt.json, and optionally writes a device
// script pair. It returns the paths.
func seedXT(t *testing.T, cfg Config, mapping []byte, lua string) (string, string) {
	t.Helper()
	if err := os.WriteFile(cfg.SaltPath(), append(testSalt, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if mapping == nil {
		mapping = []byte(readFile(t, xtMappingFile))
	}
	mappingPath := filepath.Join(cfg.ConfigDir, "mapping-xt.json")
	if err := os.WriteFile(mappingPath, mapping, 0o644); err != nil {
		t.Fatal(err)
	}
	luaPath := filepath.Join(cfg.DeviceDir, "XTouchOne.lua")
	iniPath := filepath.Join(cfg.DeviceDir, xtIniScript)
	if lua != "" {
		if err := os.WriteFile(luaPath, []byte(lua), 0o644); err != nil {
			t.Fatal(err)
		}
		ini := "[info]\n; fixture\nscript=XTouchOne.lua\nchecksum=" + strings.Repeat("0", 64) + "\n"
		if err := os.WriteFile(iniPath, []byte(ini), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return luaPath, iniPath
}

func snapshotDir(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		out[e.Name()] = readFile(t, filepath.Join(dir, e.Name()))
	}
	return out
}

func TestDeployButtonMapEndToEnd(t *testing.T) {
	cfg := newTestConfig(t)
	ctrl := xtController(t)
	source := readFile(t, xtFixtureFile)
	luaPath, iniPath := seedXT(t, cfg, nil, source)
	oldIni := readFile(t, iniPath)

	res := DeployButtonMap(cfg, ctrl)
	if !res.OK {
		t.Fatalf("deploy failed: %+v", res.Steps)
	}
	if res.Controller != "xt" || !res.Restarted {
		t.Fatalf("unexpected result: controller=%q restarted=%v", res.Controller, res.Restarted)
	}

	got := readFile(t, luaPath)
	begin, end, _ := findButtonMarkers(source)
	lines := splitLinesKeepEnds(source)
	if !strings.HasPrefix(got, strings.Join(lines[:begin], "")) {
		t.Fatalf("deploy changed code before the markers")
	}
	if !strings.HasSuffix(got, strings.Join(lines[end+1:], "")) {
		t.Fatalf("deploy changed code after the markers")
	}

	entries, err := buttonMapEntries(readXTMapping(t), xtMappingFile)
	if err != nil {
		t.Fatal(err)
	}
	table := parseActionTable(markerRegion(t, got))
	for _, e := range entries {
		if table[e.CC] != e.Control {
			t.Fatalf("deployed table has cc %d = %q, want %q", e.CC, table[e.CC], e.Control)
		}
	}

	// The checksum must cover the bytes that landed, not what we meant to write.
	sum := sha256.Sum256(append([]byte(got), testSalt...))
	want := hex.EncodeToString(sum[:])
	ini := readFile(t, iniPath)
	if gotChecksum := checksumFromIni(ini); gotChecksum != want {
		t.Fatalf("checksum on disk %s does not match sha256(lua||salt) %s", gotChecksum, want)
	}
	if res.Checksum != want {
		t.Fatalf("result reports checksum %s, want %s", res.Checksum, want)
	}
	// Only the checksum line may change in the .ini.
	if strings.Split(ini, "\n")[0] != "[info]" || !strings.Contains(ini, "script=XTouchOne.lua") {
		t.Fatalf("deploy disturbed the .ini:\n%s", ini)
	}
	if strings.Count(ini, "checksum=") != 1 {
		t.Fatalf("deploy left %d checksum lines", strings.Count(ini, "checksum="))
	}

	// Both originals are one `mv` away.
	if bak := readFile(t, luaPath+".bak"); bak != source {
		t.Fatalf("lua backup is not the previous script")
	}
	if bak := readFile(t, iniPath+".bak"); bak != oldIni {
		t.Fatalf("ini backup is not the previous .ini")
	}
}

// A refusal must write nothing at all: no half-merged script, no .bak, no new ini.
func TestDeployButtonMapRefusesWithoutWriting(t *testing.T) {
	pressOnly := func() []byte {
		mapping := readXTMapping(t)
		controls, _ := mapping.Get("controls")
		setControlField(controls.Arr[0], "press_only", &Value{Kind: kBool, Bool: true})
		data, err := EncodeValue(mapping)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	empty := []byte(`{"name":"XTouchOne","device":"X-Touch One","manufacturer":"Behringer",
		"input":"X-Touch One","output":"X-Touch One","channel":0,"controls":[]}`)

	fixture := readFile(t, xtFixtureFile)
	duplicated := strings.Replace(fixture, buttonMapBegin+"\n", buttonMapBegin+"\n"+buttonMapBegin+"\n", 1)

	cases := []struct {
		name     string
		lua      string
		mapping  []byte
		wantStep string
	}{
		{"missing markers", "local ACTION = {}\n", nil, "check markers"},
		{"duplicated markers", duplicated, nil, "check markers"},
		{"empty mapping", fixture, empty, "validate mapping"},
		{"control the region cannot express", fixture, pressOnly(), "validate mapping"},
		{"no device script", "", nil, "read device script"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := newTestConfig(t)
			seedXT(t, cfg, tc.mapping, tc.lua)
			before := snapshotDir(t, cfg.DeviceDir)
			res := DeployButtonMap(cfg, xtController(t))
			if res.OK {
				t.Fatalf("deploy accepted bad input")
			}
			if step := stepNamed(t, res, tc.wantStep); step.OK {
				t.Fatalf("step %q should have failed: %+v", tc.wantStep, step)
			}
			after := snapshotDir(t, cfg.DeviceDir)
			if !reflect.DeepEqual(before, after) {
				t.Fatalf("a refusal wrote into the device folder:\n before: %v\n after: %v", keys(before), keys(after))
			}
		})
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// TestXTReferenceMatchesScript keeps controls/xtouchone.json honest against the hand-written script:
// the mapping must be exactly the ACTION table, and it must not claim the display/jog/shift CCs.
func TestXTReferenceMatchesScript(t *testing.T) {
	source, err := os.ReadFile(xtScriptFile)
	if err != nil {
		t.Skip("the X-Touch script is not in this checkout:", err)
	}
	entries, err := buttonMapEntries(readXTMapping(t), xtMappingFile)
	if err != nil {
		t.Fatal(err)
	}
	table := parseActionTable(markerRegion(t, string(source)))
	if len(table) != len(entries) {
		t.Fatalf("script has %d ACTION entries, mapping has %d", len(table), len(entries))
	}
	for _, e := range entries {
		if table[e.CC] != e.Control {
			t.Fatalf("cc %d is %q in the script, %q in the mapping", e.CC, table[e.CC], e.Control)
		}
	}
	for _, handWritten := range []int{70, 88, 32, 64} {
		if _, claimed := table[handWritten]; claimed {
			t.Fatalf("cc %d belongs to the hand-written display/jog/shift code", handWritten)
		}
	}
	// The checked-in region is already canonical, so a deploy of the same mapping writes no change.
	if got, want := markerRegion(t, string(source)), renderButtonRegion(entries); got != want {
		t.Fatalf("the script's ACTION table is not the canonical rendering of the mapping:\n got:\n%s\nwant:\n%s", got, want)
	}
}
