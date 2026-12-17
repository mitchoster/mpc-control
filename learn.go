package main

// CC learn: find out which CC a physical control sends without a MIDI sniffer on the MPC.
//
// The MPC only dispatches MIDI for numbers the running script has claimed, so listening passively
// is not enough: the running mapping has to be swapped for a probe that claims all 128 CCs and all
// 128 notes, and then swapped back. That swap is the whole risk of this feature, so:
//
//   * the original mapping is built and signed BEFORE anything is written — if it cannot be
//     restored, the run never starts;
//   * the restore and a second acvs restart live in a defer, so a timeout, a broken journalctl and
//     a failed deploy all end with the user's mapping back on the device;
//   * one learn at a time (the HTTP layer refuses a second one) and never without a salt.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	learnDefaultTimeout = 20 * time.Second
	learnMaxTimeout     = 60 * time.Second // keeps a learn inside the HTTP write timeout
	learnPollInterval   = 500 * time.Millisecond
	learnMaxPolls       = 400
	learnProbeSuffix    = " (learn probe)"
)

// LearnRequest is the POST /api/learn body. Control/Index name the slot the found number belongs
// to; the server does not need the control to exist yet, because the editor can create it.
type LearnRequest struct {
	Control        string `json:"control"`
	Index          int    `json:"index"`
	Controller     string `json:"controller,omitempty"` // empty = the C1F, the only controller learn supports
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
}

// LearnEvent is one parsed "LEARN ..." journal line.
type LearnEvent struct {
	Kind    string // "cc" or "note"
	Number  int
	Value   int
	Channel int // -1 when the line carried no channel
}

type LearnResult struct {
	OK        bool   `json:"ok"`
	Control   string `json:"control,omitempty"`
	Index     int    `json:"index,omitempty"`
	Kind      string `json:"kind,omitempty"`
	CC        int    `json:"cc"`
	Value     int    `json:"value"`
	Channel   int    `json:"channel"`
	ElapsedMS int64  `json:"elapsed_ms"`
	Steps     []Step `json:"steps"`
	Error     string `json:"error,omitempty"`
}

// probeLua is deliberately not engine.lua: no dispatch, no filters, no actions — just claim
// everything and print every message that arrives. The name has to match the mapping's name so the
// probe replaces the real script instead of loading next to it.
func probeLua(name string, channel int) string {
	return strings.Join([]string{
		"-- LEARN PROBE — written by mpc-control for one CC-learn run.",
		"-- It is replaced by the user's mapping again when the run ends. Do not edit.",
		`local M = _G[` + luaString(name) + `]`,
		`if type(M) ~= "table" then M = {}; _G[` + luaString(name) + `] = M end`,
		"",
		"local CH = " + strconv.Itoa(channel),
		"local out = print",
		"",
		"local function emit(msg)",
		`    if type(out) == "function" then pcall(out, "LEARN " .. msg) end`,
		"end",
		"",
		"local registered = false",
		"local function register()",
		"    if registered then return end",
		"    for n = 0, 127 do",
		"        pcall(function() M.mappings.script.AddCCToScript(CH, n) end)",
		"        pcall(function() M.mappings.script.AddNoteToScript(CH, n) end)",
		"    end",
		"    registered = true",
		`    emit("ready cc=128 note=128 ch=" .. CH)`,
		"end",
		"",
		"function M.OnLoad() register() end",
		"",
		"function M.HandleMIDICC(channel, cc, value)",
		`    emit("cc=" .. cc .. " v=" .. value .. " ch=" .. channel)`,
		"end",
		"",
		"function M.HandleMIDINoteOn(channel, note, velocity)",
		`    emit("note=" .. note .. " v=" .. velocity)`,
		"end",
		"",
		"function M.ResetControls() register() end",
		"",
		"function M.OnUnload()",
		"    for n = 0, 127 do",
		"        pcall(function() M.mappings.script.RemoveCCToScript(CH, n) end)",
		"        pcall(function() M.mappings.script.RemoveNoteToScript(CH, n) end)",
		"    end",
		"end",
		"",
	}, "\n")
}

var learnJournalLine = regexp.MustCompile(`LEARN\s+(cc|note)=(\d{1,3})\s+v=(\d{1,3})(?:\s+ch=(\d{1,2}))?`)
var learnReadyLine = regexp.MustCompile(`LEARN\s+ready`)
var isoStamp = regexp.MustCompile(`^(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|[+-]\d\d:?\d\d))`)

// learnSettle is how long after the probe reports "ready" its messages are still considered the
// surface settling down. The unit streams ~40 CC/s at rest, so this window is where every idle
// fader shows up; a human cannot move a hand inside it (the probe restart alone takes that long).
const learnSettle = 1200 * time.Millisecond

// learnClaimed is every (kind, number) the running mapping already owns, keyed "cc:100"/"note:60".
// Only used when the journal carries no timestamps: then a number the mapping claims is the most
// likely idle chatter, because those are the faders that stream at rest.
func learnClaimed(mapping *Value) map[string]bool {
	claimed := map[string]bool{}
	controls, _ := mapping.Get("controls")
	if !controls.IsArray() {
		return claimed
	}
	for _, control := range controls.Arr {
		typ, _ := control.Get("type")
		numbers, _ := control.Get("numbers")
		if !typ.IsString() || !numbers.IsArray() {
			continue
		}
		for _, number := range numbers.Arr {
			if n, ok := number.Int(); ok {
				claimed[typ.Str+":"+strconv.Itoa(n)] = true
			}
		}
	}
	return claimed
}

type learnLineRec struct {
	event     LearnEvent
	key       string
	ts        time.Time
	hasTS     bool
	ready     bool
	streaming bool // fourth or later message on this number
	repeat    bool // exact (kind, number, value) seen before
}

func parseLearnLines(text string) []learnLineRec {
	var lines []learnLineRec
	counts := map[string]int{}
	seen := map[string]bool{}
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimRight(raw, "\r")
		var ts time.Time
		hasTS := false
		if m := isoStamp.FindStringSubmatch(line); m != nil {
			if parsed, err := time.Parse(time.RFC3339, m[1]); err == nil {
				ts, hasTS = parsed, true
			}
			line = line[len(m[1]):]
		}
		if learnReadyLine.MatchString(line) {
			lines = append(lines, learnLineRec{key: "ready", ts: ts, hasTS: hasTS, ready: true})
			continue
		}
		m := learnJournalLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		number, _ := strconv.Atoi(m[2])
		value, _ := strconv.Atoi(m[3])
		channel := -1
		if m[4] != "" {
			channel, _ = strconv.Atoi(m[4])
		}
		event := LearnEvent{Kind: m[1], Number: number, Value: value, Channel: channel}
		key := m[1] + ":" + m[2]
		exact := key + ":" + m[3]
		lines = append(lines, learnLineRec{
			event: event, key: key, ts: ts, hasTS: hasTS,
			streaming: counts[key] >= 3, repeat: seen[exact],
		})
		counts[key]++
		seen[exact] = true
	}
	return lines
}

// ParseLearnJournal picks the gesture out of the stream, or reports that there was none.
//
// Measured behaviour this has to survive: the unit streams ~40 CC/s at rest and dirty faders
// oscillate between two positions, so "the first LEARN line wins" returns a fader nobody touched.
//
// With timestamped journal lines (journalctl -o short-iso) the split is temporal: every number
// that speaks inside learnSettle after the probe's "ready" line is idle, and the first message
// afterwards on a number that has not spoken yet is the gesture. Without timestamps the best
// available proxy is the mapping itself — a number the running mapping already claims is the
// surface talking to itself — plus the repeat/stream filters.
func ParseLearnJournal(text string, claimed map[string]bool) (LearnEvent, bool) {
	ev, found, _ := ParseLearnJournalReason(text, claimed)
	return ev, found
}

// ParseLearnJournalReason is ParseLearnJournal plus a rejection reason. It refuses a window in which
// MORE THAN ONE control moved: binding whichever came first is how a user ends up with a mute button
// on a fader. A reason of "" means "not enough evidence yet" when found is false.
func ParseLearnJournalReason(text string, claimed map[string]bool) (LearnEvent, bool, string) {
	lines := parseLearnLines(text)
	if len(lines) == 0 {
		return LearnEvent{}, false, ""
	}
	timestamped := false
	for _, l := range lines {
		if l.hasTS {
			timestamped = true
			break
		}
	}

	pick := func(lines []learnLineRec) (LearnEvent, bool, string) {
		seen := map[string]LearnEvent{}
		for _, l := range lines {
			if l.ready || l.repeat || l.streaming || l.event.Value == 0 {
				continue
			}
			seen[l.key] = l.event
		}
		if len(seen) > 1 {
			keys := make([]string, 0, len(seen))
			for k := range seen {
				keys = append(keys, k)
			}
			return LearnEvent{}, false, "more than one control moved (" + strings.Join(keys, ", ") +
				") — touch exactly one control and try again"
		}
		for _, wantPress := range []bool{true, false} {
			for _, l := range lines {
				if l.ready || l.repeat || l.streaming {
					continue
				}
				if wantPress && l.event.Value == 0 {
					continue
				}
				return l.event, true, ""
			}
		}
		return LearnEvent{}, false, ""
	}

	if !timestamped {
		var candidates []learnLineRec
		for _, l := range lines {
			if !l.ready && !claimed[l.key] {
				candidates = append(candidates, l)
			}
		}
		return pick(candidates)
	}

	start := lines[0].ts
	for _, l := range lines {
		if l.ready {
			start = l.ts
			break
		}
	}
	settleEnd := start.Add(learnSettle)
	idle := map[string]bool{}
	for _, l := range lines {
		if !l.ready && !l.ts.After(settleEnd) {
			idle[l.key] = true
		}
	}
	var candidates []learnLineRec
	for _, l := range lines {
		if !l.ready && l.ts.After(settleEnd) && !idle[l.key] {
			candidates = append(candidates, l)
		}
	}
	return pick(candidates)
}

// deviceOps is everything a learn run does on the device. Tests implement it to prove that the
// restore runs, without a device.
type deviceOps interface {
	SaveBackup(data []byte) (string, error)
	DeployProbe(name string, lua []byte, ini string) error
	Restore(name string, lua []byte, ini string) error
	Restart() error
	Journal(since time.Time) (string, error)
}

type learnOptions struct {
	Sleep   func(time.Duration)
	Now     func() time.Time
	Timeout time.Duration
}

// Learn runs one learn. It returns a result even for failures, with every step named.
func Learn(ops deviceOps, mappingBytes, salt []byte, req LearnRequest, opts learnOptions) (res LearnResult) {
	if opts.Sleep == nil {
		opts.Sleep = time.Sleep
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Timeout <= 0 {
		opts.Timeout = learnDefaultTimeout
	}
	if opts.Timeout > learnMaxTimeout {
		opts.Timeout = learnMaxTimeout
	}
	res = LearnResult{Control: req.Control, Index: req.Index, Steps: []Step{}}

	mapping, err := DecodeJSON(mappingBytes)
	if err != nil {
		return fail(&res, "read mapping", err, "")
	}
	if err := Validate(mapping, "mapping.json"); err != nil {
		return fail(&res, "validate mapping", err, "")
	}
	if err := checkLearnTarget(mapping, req); err != nil {
		return fail(&res, "check control", err, "")
	}
	name, _ := mapping.Get("name")
	channel, _ := mapping.Get("channel")
	ch, _ := channel.Int()

	if len(salt) != 36 {
		return fail(&res, "read salt", fmt.Errorf(
			"cannot sign the probe: the salt is %d bytes, 36 required — refusing to start a learn "+
				"that could not be restored", len(salt)), saltNote(len(salt)))
	}
	pass(&res, "read salt", "36 bytes, not shown")

	// Build the restore pair first. If the user's own mapping does not build, nothing is written.
	restore, err := Build(mappingBytes, "mapping.json", salt)
	if err != nil {
		return fail(&res, "sign mapping (restore copy)", err, "")
	}
	pass(&res, "sign mapping (restore copy)", fmt.Sprintf("%d bytes, checksum %s…", len(restore.Lua), shortSum(restore.Checksum)))

	backupPath, err := ops.SaveBackup(mappingBytes)
	if err != nil {
		return fail(&res, "backup mapping", err, "")
	}
	pass(&res, "backup mapping", backupPath)

	lua := []byte(probeLua(name.Str, ch))
	ini := renderIniWithComment(mapping, name.Str+".lua", name.Str+learnProbeSuffix)
	signed, checksum, err := Sign(lua, ini, salt)
	if err != nil {
		return fail(&res, "sign probe", err, "")
	}
	pass(&res, "sign probe", fmt.Sprintf("%d bytes, checksum %s…", len(lua), shortSum(checksum)))

	// From here on the user's script is about to be replaced, so the restore is already armed.
	defer func() {
		restoreOK := step(&res, "restore mapping", ops.Restore(name.Str, restore.Lua, restore.Ini), name.Str+".lua")
		restartOK := step(&res, "restart acvs (restore)", ops.Restart(), "systemctl restart acvs")
		if !restoreOK || !restartOK {
			res.OK = false
			msg := "restore failed — the device may still run the learn probe; deploy again from the Advanced tab"
			if res.Error == "" {
				res.Error = msg
			} else {
				res.Error += "; " + msg
			}
		}
	}()

	if err := ops.DeployProbe(name.Str, lua, signed); err != nil {
		return fail(&res, "deploy probe", err, name.Str+".lua")
	}
	pass(&res, "deploy probe", name.Str+".lua / .ini (replaced again on exit)")

	started := opts.Now()
	if err := ops.Restart(); err != nil {
		return fail(&res, "restart acvs", err, "the probe is not running, so no MIDI will arrive")
	}
	pass(&res, "restart acvs", "systemctl restart acvs")

	claimed := learnClaimed(mapping)
	deadline := started.Add(opts.Timeout)
	lines := 0
	for poll := 0; poll < learnMaxPolls; poll++ {
		text, err := ops.Journal(started)
		if err != nil {
			return fail(&res, "watch journal", err, "")
		}
		lines = len(learnJournalLine.FindAllString(text, -1))
		event, found, reason := ParseLearnJournalReason(text, claimed)
		if !found && reason != "" {
			return fail(&res, "watch journal", fmt.Errorf("%s", reason), "nothing was bound")
		}
		if found {
			if event.Channel < 0 {
				event.Channel = ch
			}
			res.OK = true
			res.Kind, res.CC, res.Value, res.Channel = event.Kind, event.Number, event.Value, event.Channel
			res.ElapsedMS = opts.Now().Sub(started).Milliseconds()
			pass(&res, "watch journal", fmt.Sprintf("%s %d = %d on channel %d after %d ms (%d LEARN lines)",
				event.Kind, event.Number, event.Value, event.Channel, res.ElapsedMS, lines))
			return res
		}
		if !opts.Now().Before(deadline) {
			break
		}
		opts.Sleep(learnPollInterval)
	}
	res.Error = fmt.Sprintf("no gesture within %s — %d LEARN lines seen, all were idle chatter "+
		"or a number this mapping already claims", opts.Timeout, lines)
	step(&res, "watch journal", errTimeout(res.Error), fmt.Sprintf("%d LEARN lines", lines))
	return res
}

func checkLearnTarget(mapping *Value, req LearnRequest) error {
	if req.Control == "" {
		return fmt.Errorf("control is required")
	}
	if req.Index < 1 {
		return fmt.Errorf("index must be >= 1")
	}
	controls, _ := mapping.Get("controls")
	if controls.IsArray() {
		if control, found := findControl(controls, req.Control); found {
			if numbers, ok := control.Get("numbers"); ok && numbers.IsArray() && req.Index > len(numbers.Arr) {
				return fmt.Errorf("%s has %d slots, index %d is out of range", req.Control, len(numbers.Arr), req.Index)
			}
		}
	}
	return nil
}

func errTimeout(msg string) error { return &timeoutError{msg} }

type timeoutError struct{ msg string }

func (e *timeoutError) Error() string { return e.msg }

func saltNote(n int) string {
	if n == 0 {
		return "no salt file"
	}
	return fmt.Sprintf("%d bytes", n)
}

func pass(res *LearnResult, name, detail string) {
	res.Steps = append(res.Steps, Step{Step: name, OK: true, Detail: detail})
}

func step(res *LearnResult, name string, err error, detail string) bool {
	if err != nil {
		res.Steps = append(res.Steps, Step{Step: name, OK: false, Detail: err.Error()})
		return false
	}
	res.Steps = append(res.Steps, Step{Step: name, OK: true, Detail: detail})
	return true
}

// fail records the failing step and stops. The deferred restore (if armed) still runs.
func fail(res *LearnResult, name string, err error, detail string) LearnResult {
	if detail != "" {
		detail += ": "
	}
	detail += err.Error()
	res.Steps = append(res.Steps, Step{Step: name, OK: false, Detail: detail})
	res.OK = false
	res.Error = err.Error()
	return *res
}

// shortSum is the 12-character checksum prefix used in step details.
func shortSum(sum string) string {
	if len(sum) < 12 {
		return sum
	}
	return sum[:12]
}

// ---- the real device -------------------------------------------------------------------------

type realLearnDevice struct {
	cfg Config
}

func (d realLearnDevice) SaveBackup(data []byte) (string, error) {
	path := filepath.Join(d.cfg.ConfigDir, "mapping.learn.bak")
	if err := os.MkdirAll(d.cfg.ConfigDir, 0o755); err != nil {
		return path, err
	}
	return path, writeFileAtomic(path, data)
}

func (d realLearnDevice) DeployProbe(name string, lua []byte, ini string) error {
	return writeDevicePair(d.cfg, name, lua, ini)
}

func (d realLearnDevice) Restore(name string, lua []byte, ini string) error {
	return writeDevicePair(d.cfg, name, lua, ini)
}

func writeDevicePair(cfg Config, name string, lua []byte, ini string) error {
	if info, err := os.Stat(cfg.DeviceDir); err != nil || !info.IsDir() {
		return fmt.Errorf("device folder %s is not there — is the SD card mounted?", cfg.DeviceDir)
	}
	if err := writeFileAtomic(filepath.Join(cfg.DeviceDir, name+".lua"), lua); err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(cfg.DeviceDir, name+".ini"), []byte(ini))
}

func (d realLearnDevice) Restart() error {
	if len(d.cfg.RestartCmd) == 0 {
		return fmt.Errorf("restart is disabled (-restart '') — a probe cannot be loaded, and a learn is not possible")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, d.cfg.RestartCmd[0], d.cfg.RestartCmd[1:]...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (d realLearnDevice) Journal(since time.Time) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "journalctl", "-u", "acvs",
		"--since", "@"+strconv.FormatInt(since.Unix(), 10),
		"--no-pager", "-o", "short-iso", "-n", "4000").CombinedOutput()
	text := string(out)
	if err != nil {
		return text, fmt.Errorf("journalctl: %v: %s", err, firstLine(text))
	}
	return text, nil
}
