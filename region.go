package main

// Deploy for a hand-written script: only the BUTTON MAP region is generated.
//
// XTouchOne.lua owns the LCD SysEx, the 12-segment display, the motor fader and the jog wheel. This
// file never regenerates that script. It replaces exactly the bytes between two marker lines and
// leaves every other byte alone, then re-signs the .ini, because a stale checksum makes MPC drop
// the script with no log line.
//
// Every unexpected input is a refusal, never a guess: a missing marker, a duplicated marker, an
// END before its BEGIN, an empty button map, or a control the region cannot express. A refusal
// happens before a single byte is written.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	buttonMapBegin = "-- BEGIN MPC-CONTROL BUTTON MAP (regenerated; edit in the MPC Control web app)"
	buttonMapEnd   = "-- END MPC-CONTROL BUTTON MAP"
)

// ButtonEntry is one row of the emitted ACTION table: CC -> mpc.controlSurface name.
type ButtonEntry struct {
	CC      int
	Control string
}

// buttonMapEntries turns a mapping into the ACTION table it implies, sorted by CC.
func buttonMapEntries(mapping *Value, source string) ([]ButtonEntry, error) {
	if err := Validate(mapping, source); err != nil {
		return nil, err
	}
	controls, _ := mapping.Get("controls")
	entries := make([]ButtonEntry, 0, len(controls.Arr))
	seen := map[int]string{}
	for _, control := range controls.Arr {
		id, _ := control.Get("id")
		name := id.Str
		for _, kv := range control.Obj {
			switch kv.Key {
			case "id", "type", "numbers", "action":
			default:
				return nil, fmt.Errorf("%s/%s: %q cannot be expressed in the button map region — "+
					"remove it (the X-Touch script's display, jog and shift code is hand-written)",
					source, name, kv.Key)
			}
		}
		typ, _ := control.Get("type")
		if typ.Str != "cc" {
			return nil, fmt.Errorf("%s/%s: the button map only holds cc controls, got %q", source, name, typ.Str)
		}
		numbers, _ := control.Get("numbers")
		if len(numbers.Arr) != 1 {
			return nil, fmt.Errorf("%s/%s: one CC per button, got %d numbers", source, name, len(numbers.Arr))
		}
		cc, _ := numbers.Arr[0].Int()
		spec, _ := control.Get("action")
		if !spec.IsObject() {
			return nil, fmt.Errorf("%s/%s: mpc_hold needs {\"action\": \"mpc_hold\", \"arg\": \"<controlSurface name>\"}",
				source, name)
		}
		for _, kv := range spec.Obj {
			if kv.Key != "action" && kv.Key != "arg" {
				return nil, fmt.Errorf("%s/%s: action field %q cannot be expressed in the button map region",
					source, name, kv.Key)
			}
		}
		action, _ := spec.Get("action")
		arg, _ := spec.Get("arg")
		if action.Str != "mpc_hold" {
			return nil, fmt.Errorf("%s/%s: the button map only supports mpc_hold, got %q", source, name, action.Str)
		}
		if !arg.IsString() || strings.TrimSpace(arg.Str) == "" {
			return nil, fmt.Errorf("%s/%s: mpc_hold needs a controlSurface name in arg", source, name)
		}
		if owner, dup := seen[cc]; dup {
			return nil, fmt.Errorf("%s: cc %d is claimed by both %q and %q", source, cc, owner, name)
		}
		seen[cc] = name
		entries = append(entries, ButtonEntry{CC: cc, Control: arg.Str})
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("%s: the button map is empty — refusing to write an empty ACTION table", source)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].CC < entries[j].CC })
	return entries, nil
}

// renderButtonRegion is the exact text the markers wrap, stable across runs: sorted by CC, one entry
// per line, four-space indent, trailing comma.
func renderButtonRegion(entries []ButtonEntry) string {
	var b strings.Builder
	b.WriteString(buttonMapBegin + "\n")
	b.WriteString("local ACTION = {\n")
	for _, e := range entries {
		fmt.Fprintf(&b, "    [%d] = %s,\n", e.CC, luaString(e.Control))
	}
	b.WriteString("}\n")
	b.WriteString(buttonMapEnd + "\n")
	return b.String()
}

// splitLinesKeepEnds splits after every "\n" so joining the parts reproduces the file byte for byte.
func splitLinesKeepEnds(text string) []string {
	lines := strings.SplitAfter(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// findButtonMarkers locates the one BEGIN/END pair. Anything else is ambiguous, and a guess here
// would rewrite part of the display or motor code.
func findButtonMarkers(source string) (beginLine, endLine int, err error) {
	beginLine, endLine = -1, -1
	for i, line := range splitLinesKeepEnds(source) {
		switch strings.TrimRight(line, "\r\n") {
		case buttonMapBegin:
			if beginLine >= 0 {
				return -1, -1, fmt.Errorf("the BEGIN marker appears more than once (lines %d and %d) — refusing to guess",
					beginLine+1, i+1)
			}
			beginLine = i
		case buttonMapEnd:
			if endLine >= 0 {
				return -1, -1, fmt.Errorf("the END marker appears more than once (lines %d and %d) — refusing to guess",
					endLine+1, i+1)
			}
			endLine = i
		}
	}
	if beginLine < 0 {
		return -1, -1, fmt.Errorf("no %q line — refusing to rewrite a script without the marker; "+
			"copy the script that carries both markers, or edit it by hand", buttonMapBegin)
	}
	if endLine < 0 {
		return -1, -1, fmt.Errorf("no %q line — refusing to rewrite a script without the marker", buttonMapEnd)
	}
	if endLine <= beginLine {
		return -1, -1, fmt.Errorf("the END marker (line %d) comes before the BEGIN marker (line %d)",
			endLine+1, beginLine+1)
	}
	return beginLine, endLine, nil
}

// replaceButtonRegion replaces the marker block and nothing else.
func replaceButtonRegion(source, region string) (string, error) {
	beginLine, endLine, err := findButtonMarkers(source)
	if err != nil {
		return "", err
	}
	lines := splitLinesKeepEnds(source)
	return strings.Join(lines[:beginLine], "") + region + strings.Join(lines[endLine+1:], ""), nil
}

// DeployButtonMap is the X-Touch One's deploy: read, verify, merge one region, re-sign, verify on
// disk, restart. It is deliberately separate from Deploy(), which still generates the C1F script
// end to end.
func DeployButtonMap(cfg Config, ctrl *Controller) DeployResult {
	d := &deployer{cfg: cfg}
	res := DeployResult{Steps: []Step{}, Controller: ctrl.ID}
	mappingPath := ctrl.mappingPath(cfg)
	later := []string{"validate mapping", "read device script", "check markers", "generate button map",
		"write lua", "write ini", "verify on disk", "restart acvs"}

	mappingBytes, err := os.ReadFile(mappingPath)
	if !d.add("read mapping", err, mappingPath) {
		d.skip(later...)
		return finish(d, res)
	}
	mapping, err := DecodeJSON(mappingBytes)
	if err != nil {
		d.add("read mapping", fmt.Errorf("invalid JSON: %w", err), "")
		d.skip(later...)
		return finish(d, res)
	}
	salt, err := readSalt(cfg.SaltPath())
	if !d.add("read salt", err, fmt.Sprintf("%s (36 bytes, not shown)", cfg.SaltPath())) {
		d.skip(later...)
		return finish(d, res)
	}

	entries, err := buttonMapEntries(mapping, filepath.Base(mappingPath))
	if err != nil {
		d.add("validate mapping", err, "")
		d.skip(later[1:]...)
		return finish(d, res)
	}
	name := field(mapping, "name").Str
	d.add("validate mapping", nil, fmt.Sprintf("%s: %d buttons, mpc_hold only", name, len(entries)))

	luaPath := filepath.Join(cfg.DeviceDir, name+".lua")
	iniPath := filepath.Join(cfg.DeviceDir, name+".ini")
	res.Lua, res.Ini = luaPath, iniPath

	luaBytes, luaErr := os.ReadFile(luaPath)
	iniBytes, iniErr := os.ReadFile(iniPath)
	switch {
	case luaErr != nil:
		d.add("read device script", fmt.Errorf("the hand-written %s is not there — this app merges the "+
			"button map, it never creates that script: %w", luaPath, luaErr), "")
		d.skip(later[2:]...)
		return finish(d, res)
	case iniErr != nil:
		d.add("read device script", fmt.Errorf("no %s next to the script, so the checksum cannot be "+
			"rewritten: %w", iniPath, iniErr), "")
		d.skip(later[2:]...)
		return finish(d, res)
	}
	if got := iniValue(string(iniBytes), "script"); got != name+".lua" {
		d.add("read device script", fmt.Errorf("%s points at %q instead of %q — refusing to sign a pair "+
			"that does not belong together", iniPath, got, name+".lua"), "")
		d.skip(later[2:]...)
		return finish(d, res)
	}
	d.add("read device script", nil, fmt.Sprintf("%s (%d bytes) + %s", filepath.Base(luaPath),
		len(luaBytes), filepath.Base(iniPath)))

	beginLine, endLine, err := findButtonMarkers(string(luaBytes))
	if !d.add("check markers", err, fmt.Sprintf("one BEGIN/END pair, lines %d and %d", beginLine+1, endLine+1)) {
		d.skip(later[3:]...)
		return finish(d, res)
	}

	region := renderButtonRegion(entries)
	newLua, err := replaceButtonRegion(string(luaBytes), region)
	if err != nil { // unreachable after check markers, kept so a refactor cannot slip through
		d.add("generate button map", err, "")
		d.skip(later[4:]...)
		return finish(d, res)
	}
	newIni, checksum, err := Sign([]byte(newLua), string(iniBytes), salt)
	if err != nil {
		d.add("generate button map", err, "")
		d.skip(later[4:]...)
		return finish(d, res)
	}
	res.Checksum = checksum
	d.add("generate button map", nil, fmt.Sprintf("%d buttons sorted by CC, %d bytes on disk, region %d bytes",
		len(entries), len(newLua), len(region)))

	// Keep the previous pair one `mv` away. The files were read above, so no extra read is needed.
	backedUp := true
	for path, data := range map[string][]byte{luaPath: luaBytes, iniPath: iniBytes} {
		if err := writeFileAtomic(path+".bak", data); err != nil {
			backedUp = false
		}
	}
	if !d.add("write lua", writeFileAtomic(luaPath, []byte(newLua)), luaPath) {
		d.skip("write ini", "verify on disk", "restart acvs")
		return finish(d, res)
	}
	backupNote := ""
	if !backedUp {
		backupNote = " (warning: the .bak copy could not be written)"
	}
	if !d.add("write ini", writeFileAtomic(iniPath, []byte(newIni)), iniPath+backupNote) {
		d.skip("verify on disk", "restart acvs")
		return finish(d, res)
	}

	verifyErr, verifyDetail := verifyButtonMapOnDisk(luaPath, iniPath, region, salt)
	if !d.add("verify on disk", verifyErr, verifyDetail) {
		d.skip("restart acvs")
		return finish(d, res)
	}

	if len(cfg.RestartCmd) == 0 {
		d.steps = append(d.steps, Step{Step: "restart acvs", Skipped: true, Detail: "disabled by -restart ''"})
		return finish(d, res)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, cfg.RestartCmd[0], cfg.RestartCmd[1:]...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		d.add("restart acvs", fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out))), "")
		return finish(d, res)
	}
	d.add("restart acvs", nil, strings.Join(cfg.RestartCmd, " "))
	res.Restarted = true
	return finish(d, res)
}

// verifyButtonMapOnDisk proves what landed: re-reading the file and replacing the region with
// itself must be a no-op, and sha256(file||salt) must equal the checksum= line.
func verifyButtonMapOnDisk(luaPath, iniPath, region string, salt []byte) (error, string) {
	luaBytes, err := os.ReadFile(luaPath)
	if err != nil {
		return err, ""
	}
	iniBytes, err := os.ReadFile(iniPath)
	if err != nil {
		return err, ""
	}
	merged, err := replaceButtonRegion(string(luaBytes), region)
	if err != nil {
		return fmt.Errorf("the markers on disk no longer stand alone: %w", err), ""
	}
	if merged != string(luaBytes) {
		return fmt.Errorf("the region on disk is not the one just written"), ""
	}
	checksum := checksumFromIni(string(iniBytes))
	if len(checksum) != 64 {
		return fmt.Errorf("no 64-character checksum= line in %s", iniPath), ""
	}
	sum := sha256.New()
	sum.Write(luaBytes)
	sum.Write(salt)
	if got := hex.EncodeToString(sum.Sum(nil)); got != checksum {
		return fmt.Errorf("checksum on disk does not match sha256(device lua||salt): got %s want %s", got, checksum), ""
	}
	plain := sha256.Sum256(luaBytes)
	return nil, fmt.Sprintf("%s sha256 %s…, checksum recomputed from the file on disk, %d bytes",
		filepath.Base(luaPath), hex.EncodeToString(plain[:])[:12], len(luaBytes))
}
