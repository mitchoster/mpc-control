package main

// Go port of AKAI_MPC/VST/XTouch Map/template/gen.py.
//
// Two rules keep this a port rather than a rewrite:
//   * the emitted bytes must match gen.py exactly for the same mapping (mapping_test.go checks that
//     against a golden file produced by gen.py), and
//   * engine.lua is embedded verbatim — see engine.lua, do not edit it here.
//
// Deliberate difference: numbers are emitted through the ordered JSON value, so an int stays `1`
// and a float is printed the way Python's repr() prints it (`1.0`). Mappings in practice only use
// integers.

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
)

//go:embed engine.lua
var engineLua string

const checksumPlaceholder = "0000000000000000000000000000000000000000000000000000000000000000"

var actionDocs = map[string]string{
	"track_volume":     "0..127 -> track volume of slot N",
	"track_pan":        "0..127 -> pan of slot N (Pan 0..1, 0.5 = centre)",
	"track_send":       "0..127 -> send <arg> of slot N (0..1); requires arg 1..4",
	"track_mute":       "toggle mute of slot N",
	"track_solo":       "toggle solo of slot N",
	"track_recarm":     "toggle record arm of slot N",
	"selected_volume":  "0..127 -> volume of the selected track",
	"selected_pan":     "0..127 -> pan of the selected track",
	"selected_send":    "0..127 -> send <arg> of the selected track; requires arg 1..4",
	"focus_track":      "remember slot N as the pan/volume target (use on fader touch CCs)",
	"mpc_press":        "click an MPC front-panel control; arg is the controlSurface name (undo, stop ...)",
	"mpc_hold":         "hold an MPC front-panel control while the button is down (>=64 Press, <64 Release); arg is the controlSurface name",
	"transport_toggle": "play or stop, whichever is not running",
	"undo":             "undo the last MPC action (commandManager.Undo; falls back to the Undo button)",
	"redo":             "redo the last undone MPC action (commandManager.Redo; falls back to Shift + the Undo button)",
	"select_slot":      "focus the channel for pan and toggle its record arm",
	"set_layer":        "switch the fader layer: arg is a layer name, or 'volume' for the base action",
	"bank_up":          "move the ten faders to the next bank of ten tracks",
	"bank_down":        "move the ten faders back one bank",
	"none":             "do nothing (use as a shift layer to leave a control unbound while shifted)",
}

var sendActions = map[string]bool{"track_send": true, "selected_send": true}
var ledStates = map[string]bool{"mute": true, "solo": true, "recarm": true, "selected_pan": true, "momentary": true, "shift": true, "always": true, "never": true}

// actionList returns the action names with their one-line docs and the argument shape the UI needs:
// arg = "" (none), "send" (1..4), "layer" (a layer name) or "text" (a free string).
func actionList() []map[string]any {
	names := make([]string, 0, len(actionDocs))
	for name := range actionDocs {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]map[string]any, 0, len(names))
	for _, name := range names {
		entry := map[string]any{"name": name, "doc": actionDocs[name], "arg": ActionArgKind(name)}
		if ActionArgKind(name) == "layer" {
			entry["choices"] = LayerNames
		}
		out = append(out, entry)
	}
	return out
}

func luaString(s string) string {
	escaped := strings.ReplaceAll(s, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}

// luaValue is gen.py's lua_value(): same layout, same spacing, same trailing commas.
func luaValue(v *Value, indent int) (string, error) {
	pad := strings.Repeat("    ", indent)
	inner := strings.Repeat("    ", indent+1)

	if v == nil || v.Kind == kNull {
		return "", fmt.Errorf("cannot emit null as Lua")
	}
	switch v.Kind {
	case kBool:
		if v.Bool {
			return "true", nil
		}
		return "false", nil
	case kNumber:
		return v.Num, nil
	case kString:
		return luaString(v.Str), nil
	case kArray:
		flat := true
		for _, item := range v.Arr {
			if item.Kind != kNumber && item.Kind != kString {
				flat = false
				break
			}
		}
		parts := make([]string, 0, len(v.Arr))
		for _, item := range v.Arr {
			s, err := luaValue(item, indent+1)
			if err != nil {
				return "", err
			}
			parts = append(parts, s)
		}
		if flat {
			return "{ " + strings.Join(parts, ", ") + " }", nil
		}
		lines := make([]string, 0, len(parts))
		for _, s := range parts {
			lines = append(lines, inner+s)
		}
		return "{\n" + strings.Join(lines, ",\n") + ",\n" + pad + "}", nil
	case kObject:
		lines := make([]string, 0, len(v.Obj))
		for _, kv := range v.Obj {
			s, err := luaValue(kv.Val, indent+1)
			if err != nil {
				return "", err
			}
			lines = append(lines, inner+"["+luaString(kv.Key)+"] = "+s)
		}
		return "{\n" + strings.Join(lines, ",\n") + ",\n" + pad + "}", nil
	}
	return "", fmt.Errorf("cannot emit this JSON value as Lua")
}

func checkNumber(v *Value, where string) error {
	n, ok := v.Int()
	if !ok || n < 0 || n > 127 {
		return fmt.Errorf("%s: MIDI number must be 0..127", where)
	}
	return nil
}

// Validate is gen.py's validate(): same required keys, same order of checks, same rejections.
func Validate(mapping *Value, source string) error {
	if !mapping.IsObject() {
		return fmt.Errorf("%s: mapping must be a JSON object", source)
	}
	for _, key := range []string{"name", "device", "manufacturer", "input", "output", "channel", "controls"} {
		if !mapping.Has(key) {
			return fmt.Errorf("%s: missing required key %q", source, key)
		}
	}
	for _, key := range []string{"name", "device", "manufacturer", "input", "output"} {
		v, _ := mapping.Get(key)
		if !v.IsString() {
			return fmt.Errorf("%s: %s must be a string", source, key)
		}
	}
	ch, _ := mapping.Get("channel")
	if n, ok := ch.Int(); !ok || n < 0 || n > 15 {
		return fmt.Errorf("%s: channel must be 0..15 (0-based)", source)
	}
	if v, ok := mapping.Get("name"); ok && (v.Str == "" || strings.ContainsAny(v.Str, `/\`) || strings.HasPrefix(v.Str, ".")) {
		return fmt.Errorf("%s: name must be a plain file name (got %q)", source, v.Str)
	}

	if shift, ok := mapping.Get("shift"); ok && shift.Truthy() {
		if num, hasNumber := shift.Get("number"); hasNumber && num.Kind != kNull {
			t, _ := shift.Get("type")
			if !t.IsString() || (t.Str != "cc" && t.Str != "note") {
				return fmt.Errorf("%s: shift.type must be cc or note", source)
			}
			if err := checkNumber(num, source+": shift.number"); err != nil {
				return err
			}
		} else {
			note, _ := shift.Get("note")
			if err := checkNumber(note, source+": shift.note"); err != nil {
				return err
			}
		}
		if led, ok := shift.Get("led"); ok && led.Truthy() {
			if number, ok := led.Get("number"); ok && number.Kind != kNull {
				if err := checkNumber(number, source+": shift.led.number"); err != nil {
					return err
				}
			}
			if t, ok := led.Get("type"); ok && t.Kind != kNull {
				if !t.IsString() || (t.Str != "note" && t.Str != "cc") {
					return fmt.Errorf("%s: shift.led.type must be note or cc", source)
				}
			}
		}
	}

	controls, _ := mapping.Get("controls")
	if !controls.IsArray() {
		return fmt.Errorf("%s: controls must be a list", source)
	}
	seenIDs := map[string]bool{}
	seenNumbers := map[string]string{}
	for _, control := range controls.Arr {
		if !control.IsObject() {
			return fmt.Errorf("%s: control must be an object", source)
		}
		idv, _ := control.Get("id")
		if !idv.IsString() || idv.Str == "" {
			return fmt.Errorf("%s: control without id", source)
		}
		cid := idv.Str
		if seenIDs[cid] {
			return fmt.Errorf("%s: duplicate control id %q", source, cid)
		}
		seenIDs[cid] = true
		where := source + "/" + cid

		tv, _ := control.Get("type")
		if !tv.IsString() || (tv.Str != "cc" && tv.Str != "note") {
			return fmt.Errorf("%s: type must be cc or note", where)
		}
		typ := tv.Str
		numbers, _ := control.Get("numbers")
		if !numbers.IsArray() || len(numbers.Arr) == 0 {
			return fmt.Errorf("%s: numbers must be a non-empty list", where)
		}
		for _, number := range numbers.Arr {
			if err := checkNumber(number, where); err != nil {
				return err
			}
			n, _ := number.Int()
			key := fmt.Sprintf("%s %d", typ, n)
			if owner, dup := seenNumbers[key]; dup {
				return fmt.Errorf("%s: %s %d already claimed by %q", where, typ, n, owner)
			}
			seenNumbers[key] = cid
		}

		if deadband, ok := control.Get("deadband"); ok && deadband.Kind != kNull {
			if n, isInt := deadband.Int(); !isInt || n < 0 {
				return fmt.Errorf("%s: deadband must be a non-negative integer", where)
			}
		}
		if native, ok := control.Get("native"); ok && native.Truthy() && typ != "note" {
			return fmt.Errorf("%s: native is only meaningful for notes", where)
		}

		for _, layer := range []string{"action", "shift"} {
			spec, ok := control.Get(layer)
			if !ok || spec.Kind == kNull {
				continue
			}
			if spec.IsString() {
				spec = obj("action", spec.Str)
			}
			if !spec.IsObject() {
				return fmt.Errorf("%s: %s must be a string or an object", where, layer)
			}
			action, _ := spec.Get("action")
			if !action.IsString() || actionDocs[action.Str] == "" {
				name := "<missing>"
				if action.IsString() {
					name = action.Str
				}
				return fmt.Errorf("%s: unknown action %q", where, name)
			}
			if sendActions[action.Str] {
				arg, _ := spec.Get("arg")
				if n, ok := arg.Int(); !ok || n < 1 || n > 4 {
					return fmt.Errorf("%s: %s needs arg 1..4", where, action.Str)
				}
			}
			if action.Str == "mpc_hold" {
				arg, _ := spec.Get("arg")
				if !arg.IsString() || strings.TrimSpace(arg.Str) == "" {
					return fmt.Errorf("%s: mpc_hold needs a controlSurface name in arg", where)
				}
			}
		}
		if _, hasAction := control.Get("action"); !hasAction {
			shift, hasShift := control.Get("shift")
			if !hasShift || !shift.Truthy() {
				return fmt.Errorf("%s: no action and no shift action", where)
			}
		}

		if led, ok := control.Get("led"); ok && led.Truthy() {
			state, _ := led.Get("state")
			if !state.IsString() || !ledStates[state.Str] {
				return fmt.Errorf("%s: led.state must be one of [always momentary mute never recarm selected_pan shift solo]", where)
			}
			if t, ok := led.Get("type"); ok && t.Kind != kNull {
				if !t.IsString() || (t.Str != "note" && t.Str != "cc") {
					return fmt.Errorf("%s: led.type must be note or cc", where)
				}
			}
			if ledNumbers, ok := led.Get("numbers"); ok && ledNumbers.Kind != kNull {
				if !ledNumbers.IsArray() || len(ledNumbers.Arr) != len(numbers.Arr) {
					return fmt.Errorf("%s: led.numbers must have one entry per control slot", where)
				}
				for _, number := range ledNumbers.Arr {
					if err := checkNumber(number, where+": led"); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

// Normalise is gen.py's normalise(): shorthand expanded, one fixed key order per control.
func Normalise(mapping *Value) *Value {
	spec := &Value{Kind: kObject}
	name, _ := mapping.Get("name")
	channel, _ := mapping.Get("channel")
	spec.Obj = append(spec.Obj,
		KV{"name", name},
		KV{"channel", channel},
		KV{"comment", commentOf(mapping)},
		KV{"debug", &Value{Kind: kBool, Bool: truthyGet(mapping, "debug")}},
		KV{"controls", &Value{Kind: kArray, Arr: []*Value{}}},
	)
	controls, _ := mapping.Get("controls")
	for _, control := range controls.Arr {
		out := &Value{Kind: kObject}
		id, _ := control.Get("id")
		typ, _ := control.Get("type")
		numbers, _ := control.Get("numbers")
		out.Obj = append(out.Obj,
			KV{"id", id},
			KV{"type", typ},
			KV{"numbers", numbers},
		)
		for _, layer := range []string{"action", "shift"} {
			value, ok := control.Get(layer)
			if !ok || value.Kind == kNull {
				continue
			}
			if value.IsString() {
				value = obj("action", value.Str)
			}
			out.Obj = append(out.Obj, KV{layer, value})
		}
		for _, flag := range []string{"native", "edge", "press_only"} {
			if truthyGet(control, flag) {
				out.Obj = append(out.Obj, KV{flag, &Value{Kind: kBool, Bool: true}})
			}
		}
		for _, passthrough := range []string{"layers", "feedback"} {
			if v, ok := control.Get(passthrough); ok && v.Truthy() {
				out.Obj = append(out.Obj, KV{passthrough, v})
			}
		}
		if v, ok := control.Get("touch_numbers"); ok && v.Truthy() {
			out.Obj = append(out.Obj, KV{"touch_numbers", v})
		}
		if v, ok := control.Get("deadband"); ok && v.Truthy() {
			if n, isInt := v.Int(); isInt {
				out.Obj = append(out.Obj, KV{"deadband", &Value{Kind: kNumber, Num: strconv.Itoa(n)}})
			}
		}
		if v, ok := control.Get("led"); ok && v.Truthy() {
			out.Obj = append(out.Obj, KV{"led", v})
		}
		spec.Obj[4].Val.Arr = append(spec.Obj[4].Val.Arr, out)
	}
	if shift, ok := mapping.Get("shift"); ok && shift.Truthy() {
		spec.Obj = append(spec.Obj, KV{"shift", shift})
	}
	return spec
}

func truthyGet(v *Value, key string) bool {
	x, ok := v.Get(key)
	return ok && x.Truthy()
}

func commentOf(mapping *Value) *Value {
	if comment, ok := mapping.Get("comment"); ok && comment.IsString() && comment.Str != "" {
		return comment
	}
	device, _ := mapping.Get("device")
	return &Value{Kind: kString, Str: device.Str + " as an MPC surface"}
}

func field(spec *Value, key string) *Value {
	v, _ := spec.Get(key)
	return v
}

// RenderLua is gen.py's render(): identical header, identical SPEC subset, engine appended verbatim.
func RenderLua(spec *Value, source string) (string, error) {
	name := field(spec, "name")
	channel := field(spec, "channel")
	debug := "false"
	if field(spec, "debug").Truthy() {
		debug = "true"
	}
	specSubset := &Value{Kind: kObject}
	for _, key := range []string{"controls", "shift"} { // normalise() appends shift after controls
		if v, ok := spec.Get(key); ok {
			specSubset.Obj = append(specSubset.Obj, KV{key, v})
		}
	}
	specLua, err := luaValue(specSubset, 0)
	if err != nil {
		return "", err
	}
	header := []string{
		"-- GENERATED FILE — do not edit; edit the mapping instead.",
		"-- mapping: " + source,
		"-- generator: template/gen.py, runtime: template/engine.lua",
		"-- Measured API facts behind this file: docs/FINDINGS.md",
		"",
		`local M = _G[` + luaString(name.Str) + `]`,
		`if type(M) ~= "table" then M = {}; _G[` + luaString(name.Str) + `] = M end`,
		"",
		"local CH = " + channel.Num,
		"local OUT = 0",
		"local DEBUG = " + debug,
		"",
		"local SPEC = " + specLua,
		"",
	}
	return strings.Join(header, "\n") + "\n" + engineLua + "\n", nil
}

// RenderIni is gen.py's render_ini(), with the checksum placeholder that signing replaces.
func RenderIni(mapping *Value, luaName string) string {
	get := func(key string) string {
		v, _ := mapping.Get(key)
		if !v.IsString() {
			return ""
		}
		return v.Str
	}
	comment := get("comment")
	if comment == "" {
		comment = get("device") + " as an MPC surface"
	}
	return renderIniWithComment(mapping, luaName, comment)
}

// renderIniWithComment is RenderIni with a caller-chosen comment line. The learn probe uses it so
// a probe left behind on the SD card says what it is.
func renderIniWithComment(mapping *Value, luaName, comment string) string {
	get := func(key string) string {
		v, _ := mapping.Get(key)
		if !v.IsString() {
			return ""
		}
		return v.Str
	}
	return "[info]\n" +
		"; " + comment + "\n" +
		"device=" + get("device") + "\n" +
		"manufacturer=" + get("manufacturer") + "\n" +
		"input=" + get("input") + "\n" +
		"output=" + get("output") + "\n" +
		"script=" + luaName + "\n" +
		"scriptVersion=1.0\n" +
		"checksum=" + checksumPlaceholder + "\n"
}

// Sign is install.py's sign(): sha256(lua bytes || salt), rewritten into the ini's checksum line.
func Sign(lua []byte, ini string, salt []byte) (string, string, error) {
	if len(salt) != 36 {
		return "", "", fmt.Errorf("salt must be exactly 36 bytes, got %d", len(salt))
	}
	sum := sha256.New()
	sum.Write(lua)
	sum.Write(salt)
	checksum := hex.EncodeToString(sum.Sum(nil))

	lines := strings.Split(ini, "\n")
	replaced := false
	for i, line := range lines {
		if strings.HasPrefix(line, "checksum=") {
			lines[i] = "checksum=" + checksum
			replaced = true
			break
		}
	}
	text := strings.Join(lines, "\n")
	if !replaced {
		text = strings.TrimRight(text, "\n") + "\nchecksum=" + checksum + "\n"
	}
	return text, checksum, nil
}

// checksumFromIni reads the checksum back the way install.py does.
func checksumFromIni(ini string) string {
	for _, line := range strings.Split(ini, "\n") {
		if strings.HasPrefix(line, "checksum=") {
			return strings.TrimSpace(strings.TrimPrefix(line, "checksum="))
		}
	}
	return ""
}

func iniValue(ini, key string) string {
	for _, line := range strings.Split(ini, "\n") {
		if strings.HasPrefix(line, key+"=") {
			return strings.TrimSpace(strings.TrimPrefix(line, key+"="))
		}
	}
	return ""
}

// Build generates the two files in memory. It never touches the disk.
type Built struct {
	Name     string
	Mapping  *Value
	Spec     *Value
	Lua      []byte
	Ini      string
	Checksum string
}

func Build(mappingBytes []byte, source string, salt []byte) (*Built, error) {
	mapping, err := DecodeJSON(mappingBytes)
	if err != nil {
		return nil, fmt.Errorf("%s: invalid JSON: %w", source, err)
	}
	if err := Validate(mapping, source); err != nil {
		return nil, err
	}
	spec := Normalise(mapping)
	lua, err := RenderLua(spec, source)
	if err != nil {
		return nil, err
	}
	name := field(spec, "name").Str
	ini := RenderIni(mapping, name+".lua")
	if salt != nil {
		ini, _, err = Sign([]byte(lua), ini, salt)
		if err != nil {
			return nil, err
		}
	}
	built := &Built{Name: name, Mapping: mapping, Spec: spec, Lua: []byte(lua), Ini: ini}
	built.Checksum = checksumFromIni(built.Ini)
	return built, nil
}

func readSalt(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("salt file %s does not exist — copy the 36-byte salt there first; "+
				"this app never invents one", path)
		}
		return nil, fmt.Errorf("cannot read salt file %s: %w", path, err)
	}
	salt := []byte(strings.TrimSpace(string(data)))
	if len(salt) != 36 {
		return nil, fmt.Errorf("salt file %s must hold exactly 36 bytes, got %d", path, len(salt))
	}
	return salt, nil
}
