package main

// The Go model of engine.lua's `mpc_hold`, used by hold_test.go to pin the threshold without a Lua
// runtime. The Lua is authoritative; the test also asserts that the shipped engine carries the same
// rule, and runs the real engine under `lua` when an interpreter is installed.

const holdThreshold = 64

// holdVerb maps one incoming CC value to the engine action it must cause: a button that is down
// presses, a button that was released lets go. It is deliberately not controlSurface[name].Hold —
// Hold is a timed gesture and the script sandbox has no timer.
func holdVerb(value int) string {
	if value >= holdThreshold {
		return "Press"
	}
	return "Release"
}
