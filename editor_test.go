package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// The editor keeps the mapping as JSON and saves it with PUT /api/mapping. These tests pin what
// the browser-side edit functions must mean: an untouched mapping and an edit-then-undo both
// generate the exact bytes gen.py would have generated before the edit.

// editorSource is the file name the app always uses (the deployed script's header carries it).
const editorSource = "mapping.json"

func buildFromEditor(t *testing.T, mapping *Value) *Built {
	t.Helper()
	data, err := EncodeValue(mapping)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	built, err := Build(data, editorSource, nil)
	if err != nil {
		t.Fatalf("build from editor state: %v", err)
	}
	return built
}

func mustBaseline(t *testing.T) ([]byte, *Built) {
	t.Helper()
	data, err := os.ReadFile("testdata/console1fader-mk1.json")
	if err != nil {
		t.Fatal(err)
	}
	built, err := Build(data, editorSource, nil)
	if err != nil {
		t.Fatal(err)
	}
	return data, built
}

func TestEditorRoundTripEmitsUnchangedBytes(t *testing.T) {
	original, baseline := mustBaseline(t)
	mapping, err := DecodeJSON(original)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := EncodeValue(mapping)
	if err != nil {
		t.Fatal(err)
	}
	rebuilt, err := Build(encoded, editorSource, nil)
	if err != nil {
		t.Fatalf("the editor's own JSON no longer validates: %v\n%s", err, encoded)
	}
	if !bytes.Equal(rebuilt.Lua, baseline.Lua) {
		t.Fatalf("round trip through the editor changed the generated .lua")
	}
	if rebuilt.Ini != baseline.Ini {
		t.Fatalf("round trip through the editor changed the generated .ini")
	}
}

func TestEditorActionEditAndUndo(t *testing.T) {
	_, baseline := mustBaseline(t)

	for _, tc := range []struct {
		control          string
		action, arg      string
		undoAction, undo string
	}{
		{"fader", "track_pan", "", "track_volume", ""},
		{"mode_send1", "track_send", "2", "set_layer", "send1"},
	} {
		mapping := referenceMapping(t)
		if err := SetAction(mapping, tc.control, tc.action, tc.arg); err != nil {
			t.Fatalf("%s: %v", tc.control, err)
		}
		edited := buildFromEditor(t, mapping)
		if !strings.Contains(string(edited.Lua), `["action"] = "`+tc.action+`"`) {
			t.Fatalf("%s: generated lua does not carry %q", tc.control, tc.action)
		}
		if tc.arg != "" && !strings.Contains(string(edited.Lua), `["arg"] = `+tc.arg+`,`) {
			t.Fatalf("%s: generated lua does not carry arg %q:\n%s", tc.control, tc.arg, edited.Lua)
		}
		if err := SetAction(mapping, tc.control, tc.undoAction, tc.undo); err != nil {
			t.Fatalf("%s undo: %v", tc.control, err)
		}
		if got := buildFromEditor(t, mapping); !bytes.Equal(got.Lua, baseline.Lua) {
			t.Fatalf("%s: action edit + undo did not restore the original bytes", tc.control)
		}
	}
}

func TestEditorSlotNumberIsPerSlot(t *testing.T) {
	_, baseline := mustBaseline(t)
	mapping := referenceMapping(t)

	// fader 5 is slot index 5; changing it must leave slots 1..4 and 6..10 alone.
	if err := SetSlotNumber(mapping, "fader", 5, 111); err != nil {
		t.Fatal(err)
	}
	edited := buildFromEditor(t, mapping)
	lua := string(edited.Lua)
	if !strings.Contains(lua, "111") || strings.Contains(lua, "108") {
		t.Fatalf("slot 5 edit landed on the wrong number:\n%s", lua)
	}
	for _, untouched := range []string{"100", "102", "104", "106", "110", "112", "114", "116", "118"} {
		if !strings.Contains(lua, untouched) {
			t.Fatalf("slot 5 edit removed unrelated number %s", untouched)
		}
	}
	if err := SetSlotNumber(mapping, "fader", 5, 108); err != nil {
		t.Fatal(err)
	}
	if got := buildFromEditor(t, mapping); !bytes.Equal(got.Lua, baseline.Lua) {
		t.Fatalf("slot number edit + undo did not restore the original bytes")
	}
}

func TestEditorFlagToggleAndUndo(t *testing.T) {
	_, baseline := mustBaseline(t)
	mapping := referenceMapping(t)

	if err := SetFlag(mapping, "mute", "edge", false); err != nil {
		t.Fatal(err)
	}
	edited := string(buildFromEditor(t, mapping).Lua)
	block := luaControlBlock(t, edited, "mute")
	if strings.Contains(block, `["edge"]`) {
		t.Fatalf("clearing edge did not reach the generated lua:\n%s", block)
	}
	if !strings.Contains(luaControlBlock(t, edited, "solo"), `["edge"] = true`) {
		t.Fatalf("clearing edge on mute also removed it from another control")
	}
	if err := SetFlag(mapping, "mute", "edge", true); err != nil {
		t.Fatal(err)
	}
	if got := buildFromEditor(t, mapping); !bytes.Equal(got.Lua, baseline.Lua) {
		t.Fatalf("flag toggle + undo did not restore the original bytes")
	}
}

func TestEditorFeedbackAndLED(t *testing.T) {
	mapping := referenceMapping(t)
	if err := SetFeedback(mapping, "fader", "note"); err != nil {
		t.Fatal(err)
	}
	if err := SetLEDState(mapping, "fader", "solo"); err != nil {
		t.Fatal(err)
	}
	if err := SetLEDNumbers(mapping, "fader", []int{70, 71, 72, 73, 74, 75, 76, 77, 78, 79}); err != nil {
		t.Fatal(err)
	}
	edited := buildFromEditor(t, mapping)
	lua := string(edited.Lua)
	if !strings.Contains(lua, `["feedback"] = {`) || !strings.Contains(lua, `["type"] = "note"`) {
		t.Fatalf("feedback edit missing:\n%s", lua)
	}
	if !strings.Contains(lua, `["state"] = "solo"`) || !strings.Contains(lua, "78") {
		t.Fatalf("led edit missing:\n%s", lua)
	}
	if err := SetFeedback(mapping, "fader", "none"); err != nil {
		t.Fatal(err)
	}
	if err := SetLEDState(mapping, "fader", "none"); err != nil {
		t.Fatal(err)
	}
	if _, err := controlByID(mapping, "fader"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(buildFromEditor(t, mapping).Lua), `["action"] = "track_volume"`) {
		t.Fatalf("clearing feedback/led broke the group")
	}
}

func TestEditorAddControlForAnUnmappedHotspot(t *testing.T) {
	mapping := referenceMapping(t)
	if _, ok := findControl(mustControls(t, mapping), "display_auto"); ok {
		t.Fatal("display_auto is already in the reference mapping — pick another hotspot for this test")
	}
	if err := AddControl(mapping, "display_auto", "cc", []int{28}, "track_mute", ""); err != nil {
		t.Fatal(err)
	}
	built := buildFromEditor(t, mapping)
	if !strings.Contains(string(built.Lua), `["id"] = "display_auto"`) {
		t.Fatalf("new control is not in the generated lua")
	}
	// Adding it twice must not produce a mapping that only fails on deploy.
	if err := AddControl(mapping, "display_auto", "cc", []int{28}, "track_mute", ""); err == nil {
		t.Fatal("duplicate control id was accepted")
	}
}

func mustControls(t *testing.T, mapping *Value) *Value {
	t.Helper()
	controls, _ := mapping.Get("controls")
	return controls
}

func TestEditorRejectsInvalidEdits(t *testing.T) {
	cases := map[string]func(*Value) error{
		"unknown action":           func(m *Value) error { return SetAction(m, "fader", "fade", "") },
		"send arg 5":               func(m *Value) error { return SetAction(m, "fader", "track_send", "5") },
		"send arg text":            func(m *Value) error { return SetAction(m, "fader", "track_send", "one") },
		"arg on an argless action": func(m *Value) error { return SetAction(m, "fader", "track_volume", "1") },
		"layer arg empty":          func(m *Value) error { return SetAction(m, "mode_send1", "set_layer", "") },
		"unknown shift":            func(m *Value) error { return SetShift(m, "fader", "shrug", "") },
		"feedback kind":            func(m *Value) error { return SetFeedback(m, "fader", "midi") },
		"led state":                func(m *Value) error { return SetLEDState(m, "fader", "blink") },
		"slot 0":                   func(m *Value) error { return SetSlotNumber(m, "fader", 0, 100) },
		"slot 11":                  func(m *Value) error { return SetSlotNumber(m, "fader", 11, 100) },
		"number 128":               func(m *Value) error { return SetSlotNumber(m, "fader", 1, 128) },
		"unknown control":          func(m *Value) error { return SetAction(m, "nope", "track_mute", "") },
		"unknown flag":             func(m *Value) error { return SetFlag(m, "fader", "sparkly", true) },
		"new control no action":    func(m *Value) error { return AddControl(m, "x", "cc", []int{1}, "nope", "") },
	}
	for name, apply := range cases {
		t.Run(name, func(t *testing.T) {
			mapping := referenceMapping(t)
			if err := apply(mapping); err == nil {
				t.Fatalf("invalid edit was accepted")
			}
		})
	}
}

// luaControlBlock returns the emitted text between one control's id line and the next control.
func luaControlBlock(t *testing.T, lua, id string) string {
	t.Helper()
	start := strings.Index(lua, `["id"] = "`+id+`"`)
	if start < 0 {
		t.Fatalf("control %q is not in the generated lua", id)
	}
	rest := lua[start:]
	if end := strings.Index(rest[1:], `["id"] = "`); end >= 0 {
		return rest[:end+1]
	}
	return rest
}

func TestEncodeValueMatchesBrowserShape(t *testing.T) {
	v, err := DecodeJSON([]byte(`{"b":1,"a":[1,"x"],"c":{"d":true},"e":[],"f":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	got, err := EncodeValue(v)
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "b": 1,
  "a": [
    1,
    "x"
  ],
  "c": {
    "d": true
  },
  "e": [],
  "f": {}
}`
	if string(got) != want {
		t.Fatalf("encoded shape differs from JSON.stringify(x, null, 2):\n got:\n%s\nwant:\n%s", got, want)
	}
}
