package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The golden pair in testdata/ was produced by the python pipeline:
//
//	python3 ../"VST/XTouch Map"/template/gen.py controls/console1fader-mk1.json -o testdata
//
// Byte identity with gen.py is the contract of this port. Refresh with tools/regen-golden.sh.
func TestGoldenConsole1Fader(t *testing.T) {
	mapping, err := os.ReadFile("testdata/console1fader-mk1.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := Build(mapping, "console1fader-mk1.json", nil)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	wantLua, err := os.ReadFile("testdata/Console1FaderMk1.lua")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Lua, wantLua) {
		t.Fatalf("generated .lua differs from gen.py output: got %d bytes, want %d\n%s",
			len(got.Lua), len(wantLua), firstDiff(got.Lua, wantLua))
	}
	wantIni, err := os.ReadFile("testdata/Console1FaderMk1.ini")
	if err != nil {
		t.Fatal(err)
	}
	if got.Ini != string(wantIni) {
		t.Fatalf("generated .ini differs from gen.py output:\n got: %q\nwant: %q", got.Ini, string(wantIni))
	}
	if got.Checksum != checksumPlaceholder {
		t.Fatalf("unsigned build should keep the placeholder checksum, got %q", got.Checksum)
	}
}

// firstDiff points at the first byte that differs, with a little context on both sides.
func firstDiff(got, want []byte) string {
	n := len(got)
	if len(want) < n {
		n = len(want)
	}
	for i := 0; i < n; i++ {
		if got[i] != want[i] {
			lo := max(0, i-80)
			hi := min(n, i+80)
			return "first difference at byte " + itoa(i) + "\n got: " + string(got[lo:hi]) + "\nwant: " + string(want[lo:hi])
		}
	}
	return "one output is a prefix of the other, lengths " + itoa(len(got)) + "/" + itoa(len(want))
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}

func TestBadMappingsAreRejected(t *testing.T) {
	const head = `{"name":"X","device":"D","manufacturer":"M","input":"I","output":"O","channel":0,"controls":`
	cases := map[string]string{
		"missing controls":     `{"name":"X","device":"D","manufacturer":"M","input":"I","output":"O","channel":0}`,
		"channel out of range": `{"name":"X","device":"D","manufacturer":"M","input":"I","output":"O","channel":16,"controls":[{"id":"a","type":"cc","numbers":[1],"action":"track_volume"}]}`,
		"duplicate id":         head + `[{"id":"a","type":"cc","numbers":[1],"action":"track_volume"},{"id":"a","type":"cc","numbers":[2],"action":"track_volume"}]}`,
		"bad type":             head + `[{"id":"a","type":"ccs","numbers":[1],"action":"track_volume"}]}`,
		"number 128":           head + `[{"id":"a","type":"cc","numbers":[128],"action":"track_volume"}]}`,
		"duplicate number":     head + `[{"id":"a","type":"cc","numbers":[7],"action":"track_volume"},{"id":"b","type":"cc","numbers":[7],"action":"track_volume"}]}`,
		"unknown action":       head + `[{"id":"a","type":"cc","numbers":[1],"action":"fade"}]}`,
		"send without arg":     head + `[{"id":"a","type":"cc","numbers":[1],"action":"track_send"}]}`,
		"send arg 5":           head + `[{"id":"a","type":"cc","numbers":[1],"action":{"action":"track_send","arg":5}}]}`,
		"mpc_hold no arg":      head + `[{"id":"a","type":"cc","numbers":[1],"action":"mpc_hold"}]}`,
		"mpc_hold empty":       head + `[{"id":"a","type":"cc","numbers":[1],"action":{"action":"mpc_hold","arg":" "}}]}`,
		"bad led state":        head + `[{"id":"a","type":"cc","numbers":[1],"action":"track_mute","led":{"state":"blink"}}]}`,
		"led numbers count":    head + `[{"id":"a","type":"cc","numbers":[1,2],"action":"track_mute","led":{"state":"mute","numbers":[1]}}]}`,
		"negative deadband":    head + `[{"id":"a","type":"cc","numbers":[1],"action":"track_volume","deadband":-1}]}`,
		"native on cc":         head + `[{"id":"a","type":"cc","numbers":[1],"action":"track_mute","native":true}]}`,
		"empty numbers":        head + `[{"id":"a","type":"cc","numbers":[],"action":"track_volume"}]}`,
		"no action":            head + `[{"id":"a","type":"cc","numbers":[1]}]}`,
		"trailing garbage":     head + `[{"id":"a","type":"cc","numbers":[1],"action":"track_volume"}]}x`,
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Build([]byte(doc), "bad.json", nil); err == nil {
				t.Fatalf("accepted an invalid mapping:\n%s", doc)
			}
		})
	}
}

func TestSignRoundTrip(t *testing.T) {
	salt := []byte("0123456789abcdefghijklmnopqrstuvwxyz") // exactly 36 bytes
	lua := []byte("-- lua bytes\nlocal CH = 0\n")
	ini := RenderIni(mustMapping(t), "Console1FaderMk1.lua")

	signed, checksum, err := Sign(lua, ini, salt)
	if err != nil {
		t.Fatal(err)
	}
	if len(checksum) != 64 {
		t.Fatalf("checksum must be 64 hex chars, got %d", len(checksum))
	}
	sum := sha256.Sum256(append(append([]byte{}, lua...), salt...))
	if want := hex.EncodeToString(sum[:]); checksum != want {
		t.Fatalf("checksum is not sha256(lua||salt): got %s want %s", checksum, want)
	}
	if got := checksumFromIni(signed); got != checksum {
		t.Fatalf("checksum did not stick in the ini: read back %q", got)
	}
	if !strings.Contains(signed, "script=Console1FaderMk1.lua\n") {
		t.Fatalf("signing disturbed the ini:\n%s", signed)
	}
	if strings.Count(signed, "checksum=") != 1 {
		t.Fatalf("signing must leave exactly one checksum line")
	}
	// Signing twice must be idempotent (the deploy path re-signs a fresh ini every time).
	again, _, err := Sign(lua, signed, salt)
	if err != nil || again != signed {
		t.Fatalf("signing is not idempotent: %v", err)
	}
	// A changed lua must change the checksum.
	other, _, err := Sign([]byte("-- different\n"), ini, salt)
	if err != nil {
		t.Fatal(err)
	}
	if checksumFromIni(other) == checksum {
		t.Fatalf("checksum did not change with the lua content")
	}
	// Wrong salt sizes are refused, never trimmed into shape.
	for _, bad := range [][]byte{nil, []byte("short"), bytes.Repeat([]byte("x"), 37)} {
		if _, _, err := Sign(lua, ini, bad); err == nil {
			t.Fatalf("accepted a %d-byte salt", len(bad))
		}
	}
}

func TestIniGetsChecksumAppended(t *testing.T) {
	salt := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	signed, checksum, err := Sign([]byte("x"), "[info]\nscript=a.lua\n", salt)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(strings.TrimRight(signed, "\n"), "checksum="+checksum) {
		t.Fatalf("expected an appended checksum line, got:\n%q", signed)
	}
}

func TestReadSalt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "salt.private")
	if _, err := readSalt(path); err == nil || !strings.Contains(err.Error(), "never invents") {
		t.Fatalf("missing salt must fail loudly, got %v", err)
	}
	if err := os.WriteFile(path, []byte("0123456789abcdefghijklmnopqrstuvwxyz\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	salt, err := readSalt(path)
	if err != nil || len(salt) != 36 {
		t.Fatalf("36 bytes plus a newline must be accepted, got %d bytes, %v", len(salt), err)
	}
	if err := os.WriteFile(path, []byte("too-short\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readSalt(path); err == nil {
		t.Fatalf("a short salt must be refused")
	}
}

func TestParsePorts(t *testing.T) {
	data, err := os.ReadFile("testdata/seq-clients.txt")
	if err != nil {
		t.Fatal(err)
	}
	report := ParsePorts(string(data))
	if len(report.Clients) != 4 {
		t.Fatalf("expected 4 clients, got %d", len(report.Clients))
	}
	if report.Clients[0].Name != "System" || report.Clients[1].Name != "MPC Live II" {
		t.Fatalf("client names parsed wrong: %+v", report.Clients)
	}
	mpc := report.Clients[1]
	if len(mpc.Ports) != 4 || mpc.Ports[2].Name != "MPC MIDI Port A" {
		t.Fatalf("MPC ports parsed wrong: %+v", mpc.Ports)
	}
	if !mpc.Ports[2].In || !mpc.Ports[2].Out {
		t.Fatalf("RWeX must be both directions: %+v", mpc.Ports[2])
	}
	juce := report.Clients[2]
	if len(juce.Ports) != 4 || juce.Ports[0].In || !juce.Ports[0].Out {
		t.Fatalf("(-We-) must be output-only: %+v", juce.Ports[0])
	}
	if report.Clients[3].Ports[3].Out || !report.Clients[3].Ports[3].In {
		t.Fatalf("(r-e-) must be input-only: %+v", report.Clients[3].Ports[3])
	}
	if report.In != 12 || report.Out != 11 {
		t.Fatalf("direction counts wrong: %d in / %d out", report.In, report.Out)
	}
}

func mustMapping(t *testing.T) *Value {
	t.Helper()
	mapping, err := DecodeJSON([]byte(`{"name":"Console1FaderMk1","device":"Console 1 Fader (Mk I)","manufacturer":"Softube","input":"Console 1 Fader MIDI 1","output":"Console 1 Fader MIDI 1","channel":0,"controls":[{"id":"pan","type":"cc","numbers":[120],"action":"selected_pan"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	return mapping
}

func TestOrderPreservation(t *testing.T) {
	// Key order in the source must survive into the Lua (Python dicts are ordered).
	doc := `{"name":"X","device":"D","manufacturer":"M","input":"I","output":"O","channel":0,
	"controls":[{"id":"a","type":"cc","numbers":[1],"action":"track_volume",
	"feedback":{"zeta":1,"alpha":2},"led":{"state":"mute","type":"cc"}}]}`
	built, err := Build([]byte(doc), "x.json", nil)
	if err != nil {
		t.Fatal(err)
	}
	lua := string(built.Lua)
	zeta, alpha := strings.Index(lua, `["zeta"]`), strings.Index(lua, `["alpha"]`)
	if zeta < 0 || alpha < 0 || zeta > alpha {
		t.Fatalf("emitted key order does not follow the source")
	}
	if !strings.Contains(lua, `["state"] = "mute"`) || !strings.Contains(lua, `["type"] = "cc"`) {
		t.Fatalf("led table missing:\n%s", lua)
	}
}
