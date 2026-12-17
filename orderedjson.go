package main

// A tiny order-preserving JSON reader.
//
// Why not encoding/json into map[string]any: gen.py emits Lua from Python dicts, and Python dicts
// keep the key order of the source file. If the Go port decoded into a Go map, `layers`, `led`,
// `feedback` and `shift` would come out in random order and the generated .lua would differ from
// gen.py's byte for byte. Order is therefore part of the contract.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
)

type kind int

const (
	kNull kind = iota
	kBool
	kNumber
	kString
	kArray
	kObject
)

// Value is one JSON value, keeping object key order and the original number text.
type Value struct {
	Kind kind
	Bool bool
	Num  string // already normalised the way Python's repr() would print it
	Str  string
	Arr  []*Value
	Obj  []KV
}

type KV struct {
	Key string
	Val *Value
}

func DecodeJSON(data []byte) (*Value, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("trailing data after the JSON document")
	}
	return v, nil
}

func decodeValue(dec *json.Decoder) (*Value, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			v := &Value{Kind: kObject}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				key, ok := kt.(string)
				if !ok {
					return nil, fmt.Errorf("object key is not a string")
				}
				val, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				v.Obj = append(v.Obj, KV{Key: key, Val: val})
			}
			if _, err := dec.Token(); err != nil { // closing '}'
				return nil, err
			}
			return v, nil
		case '[':
			v := &Value{Kind: kArray, Arr: []*Value{}}
			for dec.More() {
				val, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				v.Arr = append(v.Arr, val)
			}
			if _, err := dec.Token(); err != nil { // closing ']'
				return nil, err
			}
			return v, nil
		}
		return nil, fmt.Errorf("unexpected delimiter %q", t)
	case string:
		return &Value{Kind: kString, Str: t}, nil
	case json.Number:
		return &Value{Kind: kNumber, Num: pythonNumber(t.String())}, nil
	case bool:
		return &Value{Kind: kBool, Bool: t}, nil
	case nil:
		return &Value{Kind: kNull}, nil
	}
	return nil, fmt.Errorf("unexpected JSON token %T", tok)
}

// pythonNumber keeps integers as written and prints floats the way Python's repr() does (1.0, not 1).
func pythonNumber(lit string) string {
	if !strings.ContainsAny(lit, ".eE") {
		return lit
	}
	f, err := strconv.ParseFloat(lit, 64)
	if err != nil {
		return lit
	}
	out := strconv.FormatFloat(f, 'f', -1, 64)
	if !strings.Contains(out, ".") {
		out += ".0"
	}
	return out
}

// Get returns the value for an object key. Duplicate keys resolve to the last one, like Python's json.
func (v *Value) Get(key string) (*Value, bool) {
	if v == nil || v.Kind != kObject {
		return nil, false
	}
	var found *Value
	for _, kv := range v.Obj {
		if kv.Key == key {
			found = kv.Val
		}
	}
	return found, found != nil
}

func (v *Value) Has(key string) bool {
	_, ok := v.Get(key)
	return ok
}

func (v *Value) IsString() bool { return v != nil && v.Kind == kString }
func (v *Value) IsObject() bool { return v != nil && v.Kind == kObject }
func (v *Value) IsArray() bool  { return v != nil && v.Kind == kArray }
func (v *Value) IsInt() bool {
	if v == nil || v.Kind != kNumber {
		return false
	}
	_, err := strconv.ParseInt(v.Num, 10, 64)
	return err == nil
}

// Int returns the value as int. ok is false for anything that is not an exact integer.
func (v *Value) Int() (int, bool) {
	if !v.IsInt() {
		return 0, false
	}
	n, err := strconv.ParseInt(v.Num, 10, 64)
	if err != nil {
		return 0, false
	}
	return int(n), true
}

// Truthy mirrors Python truthiness: missing/false/0/""/[]/{} are false.
func (v *Value) Truthy() bool {
	if v == nil {
		return false
	}
	switch v.Kind {
	case kNull:
		return false
	case kBool:
		return v.Bool
	case kNumber:
		f, err := strconv.ParseFloat(v.Num, 64)
		return err == nil && f != 0
	case kString:
		return v.Str != ""
	case kArray:
		return len(v.Arr) > 0
	case kObject:
		return len(v.Obj) > 0
	}
	return false
}

// EncodeValue writes the value back as JSON in the same shape JSON.stringify(x, null, 2) produces
// in the browser: two-space indent, one array element per line, keys in the order they are held.
// Numbers keep their source text, so a round trip through the editor cannot turn 1 into 1.0.
func EncodeValue(v *Value) ([]byte, error) {
	var b bytes.Buffer
	if err := encodeValue(&b, v, 0); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func encodeValue(b *bytes.Buffer, v *Value, depth int) error {
	if v == nil {
		b.WriteString("null")
		return nil
	}
	pad := strings.Repeat("  ", depth)
	inner := strings.Repeat("  ", depth+1)
	switch v.Kind {
	case kNull:
		b.WriteString("null")
	case kBool:
		b.WriteString(strconv.FormatBool(v.Bool))
	case kNumber:
		b.WriteString(v.Num)
	case kString:
		b.WriteString(jsonString(v.Str))
	case kArray:
		if len(v.Arr) == 0 {
			b.WriteString("[]")
			return nil
		}
		b.WriteString("[\n")
		for i, item := range v.Arr {
			b.WriteString(inner)
			if err := encodeValue(b, item, depth+1); err != nil {
				return err
			}
			if i < len(v.Arr)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString(pad + "]")
	case kObject:
		if len(v.Obj) == 0 {
			b.WriteString("{}")
			return nil
		}
		b.WriteString("{\n")
		for i, kv := range v.Obj {
			b.WriteString(inner)
			b.WriteString(jsonString(kv.Key))
			b.WriteString(": ")
			if err := encodeValue(b, kv.Val, depth+1); err != nil {
				return err
			}
			if i < len(v.Obj)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString(pad + "}")
	default:
		return fmt.Errorf("cannot encode JSON value of kind %d", v.Kind)
	}
	return nil
}

// jsonString quotes a string the way JavaScript does: no HTML escaping, < and > stay literal.
func jsonString(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return `""`
	}
	return strings.TrimRight(b.String(), "\n")
}

// obj builds an object from alternating key/value pairs.
func obj(pairs ...any) *Value {
	v := &Value{Kind: kObject}
	for i := 0; i+1 < len(pairs); i += 2 {
		v.Obj = append(v.Obj, KV{Key: pairs[i].(string), Val: anyValue(pairs[i+1])})
	}
	return v
}

func anyValue(x any) *Value {
	switch t := x.(type) {
	case *Value:
		return t
	case string:
		return &Value{Kind: kString, Str: t}
	case int:
		return &Value{Kind: kNumber, Num: strconv.Itoa(t)}
	case bool:
		return &Value{Kind: kBool, Bool: t}
	}
	panic(fmt.Sprintf("anyValue: unsupported %T", x))
}
