package main

// The semantics of the visual editor, as data operations on the order-preserving mapping.
//
// The browser keeps the mapping in a JS object and PUTs it back, so this file is the reference
// model of what those clicks mean — editor_test.go drives it and pins the property that matters:
// an edit and its undo produce byte-identical output from the gen.py port, and an untouched
// mapping is emitted unchanged.
//
// Only numbers[] is per slot. Every other field (action, shift, edge, feedback, led, ...) is a
// group field in the mapping format, so "fader 5" and "fader 1" share one action. The UI says so;
// this file cannot make it otherwise.

import (
	"fmt"
	"strconv"
	"strings"
)

var controlKeyOrder = []string{
	"id", "type", "numbers", "action", "shift", "native", "edge", "press_only",
	"layers", "feedback", "touch_numbers", "deadband", "led",
}

// this app's argument rules, the ones gen.py's validate() also enforces (send number) plus the
// ones it leaves to the engine (layer name, controlSurface name).
var argsendActions = map[string]bool{"track_send": true, "selected_send": true}
var argTextActions = map[string]bool{"set_layer": true, "mpc_press": true, "mpc_hold": true}

// ActionArgKind tells the UI which input to show: "", "send", "layer" or "text".
func ActionArgKind(action string) string {
	switch {
	case argsendActions[action]:
		return "send"
	case action == "set_layer":
		return "layer"
	case argTextActions[action]:
		return "text"
	}
	return ""
}

// LayerNames are the layers engine.lua can feed back to the motors; the UI offers them by name.
var LayerNames = []string{"volume", "send1", "send2", "send3"}

// argValue validates one action argument and turns it into the JSON value the mapping needs.
func argValue(action, arg string) (*Value, error) {
	arg = strings.TrimSpace(arg)
	switch ActionArgKind(action) {
	case "send":
		n, err := strconv.Atoi(arg)
		if err != nil || n < 1 || n > 4 {
			return nil, fmt.Errorf("%s needs arg 1..4, got %q", action, arg)
		}
		return &Value{Kind: kNumber, Num: strconv.Itoa(n)}, nil
	case "layer", "text":
		if arg == "" {
			return nil, fmt.Errorf("%s needs a non-empty arg", action)
		}
		return &Value{Kind: kString, Str: arg}, nil
	}
	if arg != "" {
		return nil, fmt.Errorf("%s takes no arg, got %q", action, arg)
	}
	return nil, nil
}

func controlByID(mapping *Value, id string) (*Value, error) {
	if !mapping.IsObject() {
		return nil, fmt.Errorf("mapping is not an object")
	}
	controls, _ := mapping.Get("controls")
	if !controls.IsArray() {
		return nil, fmt.Errorf("mapping has no controls list")
	}
	control, ok := findControl(controls, id)
	if !ok {
		return nil, fmt.Errorf("no control %q in the mapping", id)
	}
	return control, nil
}

func findControl(controls *Value, id string) (*Value, bool) {
	for _, c := range controls.Arr {
		v, ok := c.Get("id")
		if ok && v.IsString() && v.Str == id {
			return c, true
		}
	}
	return nil, false
}

func keyRank(key string) int {
	for i, k := range controlKeyOrder {
		if k == key {
			return i
		}
	}
	return len(controlKeyOrder)
}

// setControlField replaces a key in place or inserts it at its canonical position. Replacing is
// what keeps an untouched control's key order (and therefore the emitted Lua) unchanged.
func setControlField(control *Value, key string, value *Value) {
	for i := range control.Obj {
		if control.Obj[i].Key == key {
			control.Obj[i].Val = value
			return
		}
	}
	pos, rank := len(control.Obj), keyRank(key)
	for i, kv := range control.Obj {
		if keyRank(kv.Key) > rank {
			pos = i
			break
		}
	}
	control.Obj = append(control.Obj, KV{})
	copy(control.Obj[pos+1:], control.Obj[pos:])
	control.Obj[pos] = KV{key, value}
}

func clearControlField(control *Value, key string) {
	out := control.Obj[:0]
	for _, kv := range control.Obj {
		if kv.Key != key {
			out = append(out, kv)
		}
	}
	control.Obj = out
}

// SetSlotNumber changes the CC/note number of ONE slot. The group's other slots keep theirs.
func SetSlotNumber(mapping *Value, control string, index, number int) error {
	c, err := controlByID(mapping, control)
	if err != nil {
		return err
	}
	numbers, _ := c.Get("numbers")
	if !numbers.IsArray() {
		return fmt.Errorf("%s has no numbers list", control)
	}
	if index < 1 || index > len(numbers.Arr) {
		return fmt.Errorf("%s has %d slots, index %d is out of range", control, len(numbers.Arr), index)
	}
	if number < 0 || number > 127 {
		return fmt.Errorf("MIDI number must be 0..127, got %d", number)
	}
	numbers.Arr[index-1] = &Value{Kind: kNumber, Num: strconv.Itoa(number)}
	return nil
}

// SetAction sets the group-wide action. An action that takes an argument gets {"action","arg"},
// everything else gets the plain string form.
func SetAction(mapping *Value, control, action, arg string) error {
	if actionDocs[action] == "" {
		return fmt.Errorf("unknown action %q", action)
	}
	c, err := controlByID(mapping, control)
	if err != nil {
		return err
	}
	value, err := argValue(action, arg)
	if err != nil {
		return err
	}
	if value == nil {
		setControlField(c, "action", &Value{Kind: kString, Str: action})
		return nil
	}
	setControlField(c, "action", obj("action", action, "arg", value))
	return nil
}

// SetShift sets the shifted action. empty or "none" removes the shift layer.
func SetShift(mapping *Value, control, action, arg string) error {
	c, err := controlByID(mapping, control)
	if err != nil {
		return err
	}
	if action == "" || action == "none" {
		clearControlField(c, "shift")
		return nil
	}
	if actionDocs[action] == "" {
		return fmt.Errorf("unknown shift action %q", action)
	}
	value, err := argValue(action, arg)
	if err != nil {
		return err
	}
	if value == nil {
		setControlField(c, "shift", &Value{Kind: kString, Str: action})
		return nil
	}
	setControlField(c, "shift", obj("action", action, "arg", value))
	return nil
}

// SetFlag turns the boolean control flags on or off. Off means the key disappears, because
// `"edge": false` and an absent key mean the same to gen.py but only one of them is tidy.
func SetFlag(mapping *Value, control, flag string, on bool) error {
	switch flag {
	case "edge", "press_only", "native":
	default:
		return fmt.Errorf("unknown flag %q", flag)
	}
	c, err := controlByID(mapping, control)
	if err != nil {
		return err
	}
	if !on {
		clearControlField(c, flag)
		return nil
	}
	setControlField(c, flag, &Value{Kind: kBool, Bool: true})
	return nil
}

// SetFeedback: "" or "none" clears it, otherwise {"type": "cc"|"note"}.
func SetFeedback(mapping *Value, control, kind string) error {
	c, err := controlByID(mapping, control)
	if err != nil {
		return err
	}
	if kind == "" || kind == "none" {
		clearControlField(c, "feedback")
		return nil
	}
	if kind != "cc" && kind != "note" {
		return fmt.Errorf("feedback type must be cc, note or none, got %q", kind)
	}
	setControlField(c, "feedback", obj("type", kind))
	return nil
}

// SetLEDState: "" or "none" clears the LED block, otherwise sets its state and keeps type/numbers.
func SetLEDState(mapping *Value, control, state string) error {
	c, err := controlByID(mapping, control)
	if err != nil {
		return err
	}
	if state == "" || state == "none" {
		clearControlField(c, "led")
		return nil
	}
	if !ledStates[state] {
		return fmt.Errorf("led state must be one of [always momentary mute never recarm selected_pan shift solo], got %q", state)
	}
	led, ok := c.Get("led")
	if !ok || !led.IsObject() {
		led = &Value{Kind: kObject}
		setControlField(c, "led", led)
	}
	setControlField(led, "state", &Value{Kind: kString, Str: state})
	// The reference mapping mirrors the control's own numbers, so that is the sane default.
	if _, has := led.Get("type"); !has {
		if typ, ok := c.Get("type"); ok && typ.IsString() {
			setControlField(led, "type", &Value{Kind: kString, Str: typ.Str})
		}
	}
	return nil
}

// SetLEDNumbers writes led.numbers; an empty list removes the key and lets the LED use the
// control's own numbers (gen.py's documented default).
func SetLEDNumbers(mapping *Value, control string, numbers []int) error {
	c, err := controlByID(mapping, control)
	if err != nil {
		return err
	}
	led, ok := c.Get("led")
	if !ok || !led.IsObject() {
		return fmt.Errorf("%s has no led block to put numbers into", control)
	}
	if len(numbers) == 0 {
		clearControlField(led, "numbers")
		return nil
	}
	arr := &Value{Kind: kArray, Arr: []*Value{}}
	for _, n := range numbers {
		if n < 0 || n > 127 {
			return fmt.Errorf("MIDI number must be 0..127, got %d", n)
		}
		arr.Arr = append(arr.Arr, &Value{Kind: kNumber, Num: strconv.Itoa(n)})
	}
	setControlField(led, "numbers", arr)
	return nil
}

// AddControl appends a control for a hotspot that the mapping does not have yet.
func AddControl(mapping *Value, id, typ string, numbers []int, action, arg string) error {
	if id == "" || strings.ContainsAny(id, `"\\ `) {
		return fmt.Errorf("control id must be a plain word, got %q", id)
	}
	if typ != "cc" && typ != "note" {
		return fmt.Errorf("type must be cc or note, got %q", typ)
	}
	if len(numbers) == 0 {
		return fmt.Errorf("%s needs at least one MIDI number", id)
	}
	if actionDocs[action] == "" {
		return fmt.Errorf("unknown action %q", action)
	}
	controls, _ := mapping.Get("controls")
	if !controls.IsArray() {
		return fmt.Errorf("mapping has no controls list")
	}
	if _, exists := findControl(controls, id); exists {
		return fmt.Errorf("control %q already exists", id)
	}
	arr := &Value{Kind: kArray}
	for _, n := range numbers {
		if n < 0 || n > 127 {
			return fmt.Errorf("MIDI number must be 0..127, got %d", n)
		}
		arr.Arr = append(arr.Arr, &Value{Kind: kNumber, Num: strconv.Itoa(n)})
	}
	control := &Value{Kind: kObject}
	setControlField(control, "id", &Value{Kind: kString, Str: id})
	setControlField(control, "type", &Value{Kind: kString, Str: typ})
	setControlField(control, "numbers", arr)
	value, err := argValue(action, arg)
	if err != nil {
		return err
	}
	if value == nil {
		setControlField(control, "action", &Value{Kind: kString, Str: action})
	} else {
		setControlField(control, "action", obj("action", action, "arg", value))
	}
	controls.Arr = append(controls.Arr, control)
	return nil
}
