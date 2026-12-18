package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// at renders one journalctl -o short-iso line, ms milliseconds into the run.
func at(ms int, msg string) string {
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	return base.Add(time.Duration(ms)*time.Millisecond).Format("2006-01-02T15:04:05.000Z") +
		" mpc acvs[9]: LEARN " + msg + "\n"
}

// chatter mimics the measured unit at rest: ~40 CC/s, dirty faders oscillating between two
// positions on CC 100 and 102, right after the probe reports ready.
func chatter() string {
	var b strings.Builder
	b.WriteString(at(100, "ready cc=128 note=128 ch=0"))
	for i := 0; i < 20; i++ {
		b.WriteString(at(150+i*10, fmt.Sprintf("cc=100 v=%d ch=0", 38+10*(i%2))))
		b.WriteString(at(155+i*10, fmt.Sprintf("cc=102 v=%d ch=0", 62+2*(i%2))))
	}
	return b.String()
}

// press is the gesture: a button reporting its state, 127 then 0, two and a half seconds in.
func press(number int) string {
	return at(2500, fmt.Sprintf("cc=%d v=127 ch=0", number)) +
		at(2510, fmt.Sprintf("cc=%d v=0 ch=0", number))
}

func referenceClaimed(t *testing.T) map[string]bool {
	t.Helper()
	return learnClaimed(referenceMapping(t))
}

func TestParseLearnJournalPicksThePress(t *testing.T) {
	journal := chatter() + press(27)
	event, found := ParseLearnJournal(journal, referenceClaimed(t))
	if !found {
		t.Fatalf("the press was not found in %d lines of chatter", strings.Count(journal, "\n"))
	}
	if event.Kind != "cc" || event.Number != 27 || event.Value != 127 || event.Channel != 0 {
		t.Fatalf("picked the wrong event: %+v", event)
	}
}

func TestParseLearnJournalIgnoresChatterOnly(t *testing.T) {
	if event, found := ParseLearnJournal(chatter(), referenceClaimed(t)); found {
		t.Fatalf("idle fader chatter was reported as a gesture: %+v", event)
	}
}

func TestParseLearnJournalNotesAndRepeats(t *testing.T) {
	journal := at(100, "ready cc=128 note=128 ch=0") +
		at(200, "note=36 v=127") + at(210, "note=36 v=0") +
		at(2500, "note=60 v=100") + at(2510, "note=60 v=100")
	event, found := ParseLearnJournal(journal, map[string]bool{})
	if !found || event.Kind != "note" || event.Number != 60 {
		t.Fatalf("note learn picked %+v found=%v", event, found)
	}
	if event.Channel != -1 {
		t.Fatalf("a line without ch= must report channel -1, got %d", event.Channel)
	}
}

func TestParseLearnJournalPrefersPressOverRelease(t *testing.T) {
	journal := at(100, "ready cc=128 note=128 ch=0") +
		at(2000, "cc=17 v=0 ch=0") + at(2010, "cc=18 v=127 ch=0")
	event, found := ParseLearnJournal(journal, map[string]bool{})
	if !found || event.Number != 18 || event.Value != 127 {
		t.Fatalf("the release won over the press: %+v", event)
	}
}

// Without timestamps the mapping's own numbers are the fallback filter, so an unclaimed number is
// still learnable. This is the path for a journalctl that cannot do short-iso.
func TestParseLearnJournalFallbackWithoutTimestamps(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 20; i++ {
		fmt.Fprintf(&b, "LEARN cc=100 v=%d ch=0\n", 38+10*(i%2))
	}
	b.WriteString("LEARN cc=28 v=127 ch=0\n")
	event, found := ParseLearnJournal(b.String(), referenceClaimed(t))
	if !found || event.Number != 28 {
		t.Fatalf("fallback filter picked %+v found=%v", event, found)
	}
}

func TestProbeLuaClaimsEverything(t *testing.T) {
	lua := probeLua("Console1FaderMk1", 0)
	for _, want := range []string{
		`_G["Console1FaderMk1"]`,
		"for n = 0, 127 do",
		"AddCCToScript(CH, n)",
		"AddNoteToScript(CH, n)",
		`emit("cc="`,
		"HandleMIDINoteOn",
		`"LEARN " .. msg`,
	} {
		if !strings.Contains(lua, want) {
			t.Fatalf("probe lua is missing %q:\n%s", want, lua)
		}
	}
	// It must not drag engine.lua in: this is a 40-line probe, not a second runtime.
	if strings.Contains(lua, "SPEC.controls") {
		t.Fatalf("probe lua looks like the real engine")
	}
}

// ---- learn orchestration with a fake device --------------------------------------------------

type fakeDevice struct {
	snapshots []string
	polls     int
	calls     []string
	poll      int

	deployErr, restoreErr, restartErr, journalErr, backupErr error

	lua, ini                 string
	restoredLua, restoredIni string
}

func (f *fakeDevice) SaveBackup(data []byte) (string, error) {
	f.calls = append(f.calls, "backup")
	if f.backupErr != nil {
		return "", f.backupErr
	}
	return "/data/mpc-control/mapping.learn.bak", nil
}

func (f *fakeDevice) DeployProbe(name string, lua []byte, ini string) error {
	f.calls = append(f.calls, "deploy")
	f.lua, f.ini = string(lua), ini
	return f.deployErr
}

func (f *fakeDevice) Restore(name string, lua []byte, ini string) error {
	f.calls = append(f.calls, "restore")
	f.restoredLua, f.restoredIni = string(lua), ini
	return f.restoreErr
}

func (f *fakeDevice) Restart() error {
	f.calls = append(f.calls, "restart")
	return f.restartErr
}

func (f *fakeDevice) Journal(since time.Time) (string, error) {
	f.calls = append(f.calls, "journal")
	if f.journalErr != nil {
		return "", f.journalErr
	}
	if len(f.snapshots) == 0 {
		return "", nil
	}
	i := f.polls
	if i >= len(f.snapshots) {
		i = len(f.snapshots) - 1
	}
	f.polls++
	return f.snapshots[i], nil
}

func countCalls(f *fakeDevice, name string) int {
	n := 0
	for _, c := range f.calls {
		if c == name {
			n++
		}
	}
	return n
}

func testLearnOptions(timeout time.Duration) learnOptions {
	now := time.Unix(1700000000, 0)
	return learnOptions{
		Timeout: timeout,
		Sleep:   func(time.Duration) {},
		Now: func() time.Time {
			now = now.Add(time.Second)
			return now
		},
	}
}

func learnFixture(t *testing.T) ([]byte, []byte) {
	t.Helper()
	mapping, err := os.ReadFile("testdata/console1fader-mk1.json")
	if err != nil {
		t.Fatal(err)
	}
	return mapping, testSalt
}

func TestLearnFindsCCAndRestores(t *testing.T) {
	mapping, salt := learnFixture(t)
	device := &fakeDevice{snapshots: []string{chatter(), chatter() + press(27)}}

	res := Learn(device, mapping, salt, LearnRequest{Control: "mode_send1", Index: 1}, testLearnOptions(10*time.Second))
	if !res.OK {
		t.Fatalf("learn failed: %s\n%+v", res.Error, res.Steps)
	}
	if res.Kind != "cc" || res.CC != 27 || res.Value != 127 || res.Channel != 0 {
		t.Fatalf("wrong learn result: %+v", res)
	}
	if res.ElapsedMS != 2000 {
		t.Fatalf("elapsed = %d ms, want 2000", res.ElapsedMS)
	}
	if countCalls(device, "restore") != 1 {
		t.Fatalf("restore did not run exactly once: %v", device.calls)
	}
	if countCalls(device, "restart") != 2 {
		t.Fatalf("expected a restart before and after the probe, got: %v", device.calls)
	}
	// The restore must put back the user's own generated script, not the probe.
	restored, err := Build(mapping, "mapping.json", salt)
	if err != nil {
		t.Fatal(err)
	}
	if device.restoredLua != string(restored.Lua) || device.restoredIni != restored.Ini {
		t.Fatalf("restore wrote something other than the mapping's own lua/ini")
	}
}

func TestLearnProbeIniCopiesTheDevicePorts(t *testing.T) {
	mapping, salt := learnFixture(t)
	device := &fakeDevice{snapshots: []string{chatter() + press(27)}}
	if res := Learn(device, mapping, salt, LearnRequest{Control: "fader", Index: 1}, testLearnOptions(5*time.Second)); !res.OK {
		t.Fatalf("learn failed: %s", res.Error)
	}
	for _, want := range []string{
		"device=Console 1 Fader (Mk I)",
		"manufacturer=Softube",
		"input=Console 1 Fader MIDI 1",
		"output=Console 1 Fader MIDI 1",
		"script=Console1FaderMk1.lua",
		"learn probe",
	} {
		if !strings.Contains(device.ini, want) {
			t.Fatalf("probe ini is missing %q:\n%s", want, device.ini)
		}
	}
	if got := checksumFromIni(device.ini); len(got) != 64 {
		t.Fatalf("probe ini is not signed, checksum %q", got)
	}
	if !strings.Contains(device.lua, "for n = 0, 127") {
		t.Fatalf("deployed lua is not the probe")
	}
}

func TestLearnRestoresAfterTimeout(t *testing.T) {
	mapping, salt := learnFixture(t)
	device := &fakeDevice{snapshots: []string{chatter()}}

	res := Learn(device, mapping, salt, LearnRequest{Control: "display_auto", Index: 1}, testLearnOptions(3*time.Second))
	if res.OK {
		t.Fatalf("a learn without a gesture must not report ok: %+v", res)
	}
	if !strings.Contains(res.Error, "no gesture") {
		t.Fatalf("timeout error does not say what happened: %q", res.Error)
	}
	if countCalls(device, "restore") != 1 || countCalls(device, "restart") != 2 {
		t.Fatalf("timeout skipped the restore: %v", device.calls)
	}
	last := device.calls[len(device.calls)-1]
	if last != "restart" {
		t.Fatalf("restore must end with a restart, got %v", device.calls)
	}
}

func TestLearnRestoresWhenTheDeployFails(t *testing.T) {
	mapping, salt := learnFixture(t)
	device := &fakeDevice{deployErr: fmt.Errorf("device folder is gone")}
	res := Learn(device, mapping, salt, LearnRequest{Control: "fader", Index: 1}, testLearnOptions(3*time.Second))
	if res.OK {
		t.Fatalf("a failed deploy must not report ok")
	}
	if countCalls(device, "restore") != 1 {
		t.Fatalf("restore did not run after a failed deploy: %v", device.calls)
	}
}

func TestLearnReportsARestoreFailure(t *testing.T) {
	mapping, salt := learnFixture(t)
	device := &fakeDevice{
		snapshots:  []string{press(27)},
		restoreErr: fmt.Errorf("disk full"),
	}
	res := Learn(device, mapping, salt, LearnRequest{Control: "fader", Index: 1}, testLearnOptions(3*time.Second))
	if res.OK {
		t.Fatalf("a failed restore must not report ok")
	}
	if !strings.Contains(res.Error, "restore failed") {
		t.Fatalf("the user is not told to deploy again: %q", res.Error)
	}
}

func TestLearnRefusesWithoutASalt(t *testing.T) {
	mapping, _ := learnFixture(t)
	device := &fakeDevice{snapshots: []string{chatter() + press(27)}}
	res := Learn(device, mapping, nil, LearnRequest{Control: "fader", Index: 1}, testLearnOptions(3*time.Second))
	if res.OK {
		t.Fatalf("learn without a salt must fail")
	}
	if !strings.Contains(res.Error, "cannot sign") {
		t.Fatalf("error should explain the signing refusal: %q", res.Error)
	}
	if len(device.calls) != 0 {
		t.Fatalf("nothing may touch the device without a salt, got %v", device.calls)
	}
}

func TestLearnRejectsAnOutOfRangeSlot(t *testing.T) {
	mapping, salt := learnFixture(t)
	device := &fakeDevice{}
	res := Learn(device, mapping, salt, LearnRequest{Control: "fader", Index: 11}, testLearnOptions(3*time.Second))
	if res.OK || !strings.Contains(res.Error, "out of range") {
		t.Fatalf("index 11 on a 10-slot control was not rejected: %+v", res)
	}
	if len(device.calls) != 0 {
		t.Fatalf("nothing may be written for an out-of-range slot")
	}
}

// ---- HTTP surface ----------------------------------------------------------------------------

func TestLearnEndpointGuards(t *testing.T) {
	cfg := newTestConfig(t)
	seed(t, cfg, "")
	app := &server{cfg: cfg, seqFile: "testdata/seq-clients.txt"}
	srv := httptest.NewServer(app.handler())
	t.Cleanup(srv.Close)

	if res, _ := do(t, "GET", srv.URL+"/api/learn", ""); res.StatusCode != 405 {
		t.Fatalf("GET /api/learn = %d, want 405", res.StatusCode)
	}
	if res, _ := do(t, "POST", srv.URL+"/api/learn", "{}"); res.StatusCode != 400 {
		t.Fatalf("POST without control = %d, want 400", res.StatusCode)
	}
	if res, _ := do(t, "POST", srv.URL+"/api/learn", `{"control":"fader","index":1,"timeout_seconds":1}`); res.StatusCode != 500 {
		// The restart command is `true` here, so the learn runs and times out on an empty journal.
		t.Fatalf("learn against an empty journal = %d, want 500", res.StatusCode)
	}

	// One at a time.
	app.learning = true
	res, body := do(t, "POST", srv.URL+"/api/learn", `{"control":"fader","index":1}`)
	if res.StatusCode != 409 {
		t.Fatalf("concurrent learn = %d, want 409: %s", res.StatusCode, body)
	}
	app.learning = false

	// No salt: refused before anything is written.
	if err := os.Remove(cfg.SaltPath()); err != nil {
		t.Fatal(err)
	}
	res, body = do(t, "POST", srv.URL+"/api/learn", `{"control":"fader","index":1}`)
	if res.StatusCode != 409 || !strings.Contains(string(body), "never invents") {
		t.Fatalf("missing salt = %d: %s", res.StatusCode, body)
	}
	var result LearnResult
	if err := json.Unmarshal(body, &result); err != nil || result.OK {
		t.Fatalf("missing salt must answer with a failed LearnResult: %s", body)
	}
}

func TestLearnEndpointWithoutMapping(t *testing.T) {
	srv, _ := newTestServer(t)
	if res, body := do(t, "POST", srv.URL+"/api/learn", `{"control":"fader","index":1}`); res.StatusCode != 404 {
		t.Fatalf("learn without mapping = %d: %s", res.StatusCode, body)
	}
}
