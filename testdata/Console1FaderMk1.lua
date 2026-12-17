-- GENERATED FILE — do not edit; edit the mapping instead.
-- mapping: console1fader-mk1.json
-- generator: template/gen.py, runtime: template/engine.lua
-- Measured API facts behind this file: docs/FINDINGS.md

local M = _G["Console1FaderMk1"]
if type(M) ~= "table" then M = {}; _G["Console1FaderMk1"] = M end

local CH = 0
local OUT = 0
local DEBUG = false

local SPEC = {
    ["controls"] = {
        {
            ["id"] = "fader",
            ["type"] = "cc",
            ["numbers"] = { 100, 102, 104, 106, 108, 110, 112, 114, 116, 118 },
            ["action"] = {
                ["action"] = "track_volume",
            },
            ["layers"] = {
                ["send1"] = {
                    ["action"] = "track_send",
                    ["arg"] = 1,
                },
                ["send2"] = {
                    ["action"] = "track_send",
                    ["arg"] = 2,
                },
                ["send3"] = {
                    ["action"] = "track_send",
                    ["arg"] = 3,
                },
            },
            ["feedback"] = {
                ["type"] = "cc",
            },
            ["touch_numbers"] = { 10, 9, 8, 7, 6, 5, 4, 3, 2, 1 },
            ["deadband"] = 1,
        },
        {
            ["id"] = "touch",
            ["type"] = "cc",
            ["numbers"] = { 10, 9, 8, 7, 6, 5, 4, 3, 2, 1 },
            ["action"] = {
                ["action"] = "focus_track",
            },
        },
        {
            ["id"] = "pan",
            ["type"] = "cc",
            ["numbers"] = { 120 },
            ["action"] = {
                ["action"] = "selected_pan",
            },
        },
        {
            ["id"] = "mode_volume",
            ["type"] = "cc",
            ["numbers"] = { 21 },
            ["action"] = {
                ["action"] = "set_layer",
                ["arg"] = "volume",
            },
            ["edge"] = true,
        },
        {
            ["id"] = "mode_send1",
            ["type"] = "cc",
            ["numbers"] = { 27 },
            ["action"] = {
                ["action"] = "set_layer",
                ["arg"] = "send1",
            },
            ["edge"] = true,
        },
        {
            ["id"] = "mode_send2",
            ["type"] = "cc",
            ["numbers"] = { 26 },
            ["action"] = {
                ["action"] = "set_layer",
                ["arg"] = "send2",
            },
            ["edge"] = true,
        },
        {
            ["id"] = "mode_send3",
            ["type"] = "cc",
            ["numbers"] = { 25 },
            ["action"] = {
                ["action"] = "set_layer",
                ["arg"] = "send3",
            },
            ["edge"] = true,
        },
        {
            ["id"] = "select",
            ["type"] = "cc",
            ["numbers"] = { 61, 58, 55, 52, 49, 46, 43, 40, 37, 34 },
            ["action"] = {
                ["action"] = "select_slot",
            },
            ["edge"] = true,
            ["led"] = {
                ["type"] = "cc",
                ["state"] = "recarm",
            },
        },
        {
            ["id"] = "mute",
            ["type"] = "cc",
            ["numbers"] = { 62, 59, 56, 53, 50, 47, 44, 41, 38, 35 },
            ["action"] = {
                ["action"] = "track_mute",
            },
            ["edge"] = true,
            ["led"] = {
                ["type"] = "cc",
                ["state"] = "mute",
            },
        },
        {
            ["id"] = "solo",
            ["type"] = "cc",
            ["numbers"] = { 63, 60, 57, 54, 51, 48, 45, 42, 39, 36 },
            ["action"] = {
                ["action"] = "track_solo",
            },
            ["edge"] = true,
            ["led"] = {
                ["type"] = "cc",
                ["state"] = "solo",
            },
        },
        {
            ["id"] = "page_up",
            ["type"] = "cc",
            ["numbers"] = { 32 },
            ["action"] = {
                ["action"] = "bank_up",
            },
            ["edge"] = true,
        },
        {
            ["id"] = "page_down",
            ["type"] = "cc",
            ["numbers"] = { 33 },
            ["action"] = {
                ["action"] = "bank_down",
            },
            ["edge"] = true,
        },
        {
            ["id"] = "assignable1",
            ["type"] = "cc",
            ["numbers"] = { 22 },
            ["action"] = {
                ["action"] = "mpc_press",
                ["arg"] = "barForward",
            },
            ["edge"] = true,
        },
        {
            ["id"] = "assignable2",
            ["type"] = "cc",
            ["numbers"] = { 23 },
            ["action"] = {
                ["action"] = "transport_toggle",
            },
            ["edge"] = true,
        },
        {
            ["id"] = "assignable3",
            ["type"] = "cc",
            ["numbers"] = { 24 },
            ["action"] = {
                ["action"] = "mpc_press",
                ["arg"] = "barBack",
            },
            ["edge"] = true,
        },
        {
            ["id"] = "solo_ok",
            ["type"] = "cc",
            ["numbers"] = { 18 },
            ["action"] = {
                ["action"] = "mpc_press",
                ["arg"] = "undo",
            },
            ["edge"] = true,
        },
    },
}

-- Generic engine for MPC controller scripts (mpc-controller-scripts/template).
--
-- gen.py concatenates this file after a header that defines, in this order:
--   M     the device table MPC pre-creates for the script (midiOut / mappings live on it)
--   CH    0-based MIDI channel (8 = channel 9)
--   OUT   index of the `output=` line in the .ini (0 when there is one)
--   DEBUG boolean, adds "MPCTDBG ..." lines to the journal
--   SPEC  the mapping table, generated from the .json config
--
-- Everything here is a local/upvalue on purpose: MPC calls the handlers from C, and inside such a
-- callback a *global* function resolves to nil, so `pcall(fn)` silently does nothing (FINDINGS #2).

-- MPCSuite shared prelude (keep in sync with Lab/controllers-suite/suite.lua) — idempotent.
local S = type(_G) == "table" and _G.MPCSuite or nil
if type(S) ~= "table" then
    S = {}
    if type(_G) == "table" then _G.MPCSuite = S end
end
S.version = S.version or 1
S.present = S.present or {}
S.bank = S.bank or {}
S.bankSize = S.bankSize or {}
S.focus = S.focus or {}
if type(S.register) ~= "function" then
    function S.register(name, info)
        if not name then return false end
        info = info or {}
        S.present[name] = true
        if info.bankSize and type(info.bankSize) == "number" then S.bankSize[name] = info.bankSize end
        if S.bank[name] == nil then S.bank[name] = 0 end
        return true
    end
    function S.unregister(name)
        if not name then return end
        S.present[name] = nil
        S.bank[name] = nil
    end
    function S.is_present(name) return S.present[name] == true end
    function S.set_bank(name, offset) S.bank[name] = offset or 0 end
    function S.get_bank(name) return S.bank[name] or 0 end
    function S.set_focus(name, value) S.focus[name] = value end
    function S.get_focus(name) return S.focus[name] end
    function S.names()
        local out = {}
        for k in pairs(S.present) do out[#out + 1] = k end
        table.sort(out)
        return out
    end
end

local function suite_set_bank(owner, offset)
    if type(S) == "table" and type(S.set_bank) == "function" then
        pcall(S.set_bank, owner, offset)
    end
end

local function dbg(msg)
    if DEBUG and type(print) == "function" then pcall(print, "MPCTDBG " .. msg) end
end

-- One wrong guess about an API signature must cost a feature, never the script.
local function try(fn, ...)
    local ok, a = pcall(fn, ...)
    if ok then return true, a end
    return false, a
end

local function sendCC(num, value)
    pcall(function() return M.midiOut.SendMIDICC(CH, num, value, OUT) end)
end

local function sendNote(num, value)
    pcall(function() return M.midiOut.SendMIDINoteOn(CH, num, value, OUT) end)
end

-- Ten faders, but a project can hold far more tracks: the Page buttons move a bank of ten.
local bankOffset = 0
local lastSelectionIndex = nil

-- normalTracks is 0-based and only populated once a project is open (measured 2026-11-29).
local function trackObj(i)
    local ok, t = try(function() return mpc.tracks.normalTracks[(i + bankOffset) - 1] end)
    -- the collection itself also answers here; a real track carries Volume/Name (measured)
    if ok and type(t) == "table" and (t.Volume ~= nil or t.Name ~= nil) then return t end
    return nil
end

local function trackName(i)
    local t = trackObj(i)
    if not t then return nil end
    local ok, n = try(function() return t.Name.value end)
    if ok and type(n) == "string" and n ~= "" then return n end
    return nil
end

-- Readers used by the LED layer. nil = "state unknown", which leaves the LED untouched.
local function mutedState(i)
    local t = trackObj(i)
    if not t then return nil end
    local ok, v = try(function() return t.Mute.value end)
    if ok then return v and true or false end
    return nil
end

local function soloState(i)
    local name = trackName(i)
    if not name then return nil end
    local ok, v = try(function() return mpc.tracks.GetSolo(name) end)
    if ok then return v and true or false end
    return nil
end

local function armedState(i)
    local t = trackObj(i)
    if not t then return nil end
    local ok, v = try(function() return t.RecArm.value end)
    if ok then return v and true or false end
    local name = trackName(i)
    if not name then return nil end
    local ok2, v2 = try(function() return mpc.tracks.GetTrackRecordArmed(name) end)
    if ok2 then return v2 and true or false end
    return nil
end

-- selected track. Mirrors the resolver from the device-verified xtouch/XTouchOne.lua: the proxy
-- carries Name/Volume/Index; Index is 0-based (measured 2026-11-29) and is the reliable route.
local function trackCount()
    local ok, n = try(function() return mpc.tracks.normalTracks.Count.value end)
    if ok and type(n) == "number" then return n end
    return 0
end

local function selectedName()
    local ok, obj = try(function() return mpc.tracks.currentTrack end)
    if not ok or obj == nil then return nil end
    if type(obj) == "number" then return trackName(obj) end
    if type(obj) == "string" then return obj end

    local oki, idx = try(function() return obj.Index.value end)
    if not oki then oki, idx = try(function() return obj.Index end) end
    if oki and type(idx) == "number" then
        local name = trackName(idx + 1)
        if name then return name end
        name = trackName(idx)
        if name then return name end
    end

    local okn, n = try(function() return obj.Name.value end)
    if not okn then okn, n = try(function() return obj.Name end) end
    if okn and type(n) == "string" and n ~= "" then
        for i = 1, trackCount() do
            if trackName(i) == n then return n end
        end
    end
    dbg("selected track unresolved")
    return nil
end

local function setVolume(name, value)
    if not name then return end
    -- measured: /127 moved the mixer; the raw fallback mirrors the hand-written script
    if try(function() return mpc.tracks.SetTrackVolume(name, value / 127) end) then return end
    try(function() return mpc.tracks.SetTrackVolume(name, value) end)
end

local function setPan(name, value)
    if not name then return end
    local p = (value / 127) * 2 - 1
    if try(function() return mpc.tracks.SetTrackPan(name, p) end) then return end
    try(function() return mpc.tracks.SetTrackPan(name, value) end)
end

local function setSend(name, index, value)
    if not name then return end
    -- measured: SetSend1..4 do not exist, SetSendLevel(name, index, 0..1) does
    try(function() return mpc.tracks.SetSendLevel(name, index, value / 127) end)
end

local function toggleMute(i)
    local t = trackObj(i)
    if not t then return end
    local ok, muted = try(function() return t.Mute.value end)
    if not ok then return end
    try(function() t.Mute.value = not muted end)
end

local function toggleSolo(i)
    local name = trackName(i)
    if not name then return end
    local ok, solo = try(function() return mpc.tracks.GetSolo(name) end)
    if not ok then return end
    try(function() mpc.tracks.SetSolo(name, not solo) end)
end

local function toggleArm(i)
    local t = trackObj(i)
    if not t then return end
    local ok, armed = try(function() return t.RecArm.value end)
    if ok then
        if not try(function() t.RecArm.value = not armed end) then
            try(function() t.SetRecArm(not armed) end)
        end
        return
    end
    local name = trackName(i)
    if not name then return end
    local ok2, armed2 = try(function() return mpc.tracks.GetTrackRecordArmed(name) end)
    if ok2 then try(function() mpc.tracks.SetTrackRecordArmed(name, not armed2) end) end
end

-- The fader touch strip (measured: CC 10..1 for faders 1..10) drives a "focus" slot, so the pan
-- knob can follow the fader you last grabbed instead of the MPC's selection.
local pushAll          -- forward: layer/bank actions trigger a re-sync before it is defined
local syncFeedback
local lastSeen = {}       -- edge detection for state-reporting buttons
local activeLayer = nil   -- nil = the control's own action; otherwise a named layer
local focusSlot = nil
local focusSelectionIndex = nil   -- currentTrack.Index at the moment the focus was set
local touchActive = {}

local function trackSelectedIndex()
    local ok, obj = try(function() return mpc.tracks.currentTrack end)
    if not ok or obj == nil then return nil end
    local oki, idx = try(function() return obj.Index.value end)
    if not oki then oki, idx = try(function() return obj.Index end) end
    if oki and type(idx) == "number" then return idx end
    return nil
end

-- A focus set by touching a fader must not outlive an explicit selection on the MPC screen.
-- Comparing against the selection that was current WHEN THE FOCUS WAS SET is the reliable test:
-- comparing consecutive values misses the case "focus set, then the same track selected again".
local function noticeSelection()
    local idx = trackSelectedIndex()
    if idx == nil then return end
    if lastSelectionIndex == nil then lastSelectionIndex = idx end
    if idx ~= lastSelectionIndex then
        lastSelectionIndex = idx
        local bankStart = math.floor(idx / 10) * 10
        if bankOffset ~= bankStart and (idx < bankOffset or idx >= bankOffset + 10) then
            bankOffset = bankStart
            dbg("selection bank -> " .. tostring(bankOffset))
            suite_set_bank("C1F", bankOffset)
            if syncFeedback then syncFeedback() end
        end
    end
    if focusSlot == nil or focusSelectionIndex == nil then return end
    if idx ~= focusSelectionIndex then
        focusSlot = nil
        focusSelectionIndex = nil
        dbg("selection moved -> focus cleared")
    end
end

local function targetName()
    if focusSlot then
        local name = trackName(focusSlot)
        if name then return name end
    end
    return selectedName()
end

-- The selected-track actions first resolve the name (name-based API, verified), then fall back to
-- writing the currentTrack proxy directly (its Volume property is measured listenable; writability
-- is not, so the fallback is wrapped and may simply do nothing).
local function selectedVolume(value)
    local name = targetName()
    if name then return setVolume(name, value) end
    local ok, ct = try(function() return mpc.tracks.currentTrack end)
    if ok and ct then try(function() ct.Volume.value = value / 127 end) end
end

local function selectedPan(value)
    local name = targetName()
    if name then return setPan(name, value) end
    local ok, ct = try(function() return mpc.tracks.currentTrack end)
    if ok and ct then
        local p = (value / 127) * 2 - 1
        try(function() ct.Pan.value = p end)
    end
end

local function selectedSend(value, index)
    local name = targetName()
    if name then return setSend(name, index, value) end
end

-- Actions address either one track by 1-based index, or the selected track.
-- Buttons arrive as notes with velocity 127; the track actions ignore the value.
local ACTIONS = {}

ACTIONS.track_volume = function(i, v) setVolume(trackName(i), v) end
ACTIONS.track_pan = function(i, v) setPan(trackName(i), v) end
ACTIONS.track_send = function(i, v, arg) setSend(trackName(i), arg, v) end
ACTIONS.track_mute = function(i) toggleMute(i) end
ACTIONS.track_solo = function(i) toggleSolo(i) end
ACTIONS.track_recarm = function(i) toggleArm(i) end
ACTIONS.selected_volume = function(_, v) selectedVolume(v) end
ACTIONS.selected_pan = function(_, v) selectedPan(v) end
ACTIONS.selected_send = function(_, v, arg) selectedSend(v, arg) end
ACTIONS.set_layer = function(_, _, arg)
    -- pressing the active mode again returns to the base action (volume)
    if arg and arg ~= activeLayer then
        activeLayer = arg
    else
        activeLayer = nil
    end
    dbg("layer=" .. tostring(activeLayer))
    for _, ctrl in ipairs(SPEC.controls) do
        if ctrl.feedback then pushAll(ctrl) end
    end
end

-- Select strip: focus the channel for the pan knob and toggle its record arm.
-- MPC front-panel buttons, using the call shape the device-verified X-Touch script uses.
local function pressControl(name)
    local ctrl = nil
    local ok = try(function() ctrl = mpc.controlSurface[name] end)
    if not ok or ctrl == nil then
        dbg("no controlSurface." .. tostring(name))
        return
    end
    local pressed = try(function() ctrl.Press(ctrl) end)
    if not pressed then pressed = try(function() ctrl.Press() end) end
    try(function() ctrl.Release(ctrl) end)
    try(function() ctrl.Release() end)
    dbg("press " .. tostring(name) .. " ok=" .. tostring(pressed))
end

ACTIONS.mpc_press = function(_, _, arg) pressControl(arg) end

-- A held control: Press while the button is down, Release when it comes back up. This is NOT
-- controlSurface[name].Hold — Hold is a timed gesture and the sandbox has no timer (FINDINGS #7).
-- The call shape is the one measured on the device: self-argument first, plain call as a fallback.
local function holdControl(name, down)
    local ctrl = nil
    local ok = try(function() ctrl = mpc.controlSurface[name] end)
    if not ok or ctrl == nil then
        dbg("no controlSurface." .. tostring(name))
        return
    end
    local verb = down and "Press" or "Release"
    local called = try(function() ctrl[verb](ctrl) end)
    if not called then called = try(function() ctrl[verb]() end) end
    dbg("hold " .. tostring(name) .. "." .. verb .. " ok=" .. tostring(called))
end

-- value >= 64 is "down"; below it the button was released. Buttons on units with real
-- press/release send exactly that pair, so a control can stay pressed across several messages.
ACTIONS.mpc_hold = function(_, value, arg) holdControl(arg, (value or 0) >= 64) end

ACTIONS.transport_toggle = function()
    local playing = false
    local ok, v = try(function() return mpc.sequencer.Playing.value end)
    if ok then playing = v and true or false end
    pressControl(playing and "stop" or "playStart")
end

ACTIONS.select_slot = function(i)
    focusSlot = i
    focusSelectionIndex = trackSelectedIndex()
    toggleArm(i)
end

ACTIONS.bank_up = function()
    bankOffset = bankOffset + 10
    dbg("bank=" .. bankOffset)
    suite_set_bank("C1F", bankOffset)
    syncFeedback()
end
ACTIONS.bank_down = function()
    bankOffset = math.max(0, bankOffset - 10)
    dbg("bank=" .. bankOffset)
    suite_set_bank("C1F", bankOffset)
    syncFeedback()
end

ACTIONS.focus_track = function(i, v)
    if v and v > 0 then
        focusSlot = i
        focusSelectionIndex = trackSelectedIndex()
        touchActive[i] = true
    else
        touchActive[i] = false
    end
end
ACTIONS.none = function() end

local function runAction(spec, idx, value)
    local fn = spec and ACTIONS[spec.action]
    if not fn then return false end
    fn(idx, value, spec.arg)
    return true
end

-- Some units stream their fader position continuously and chatter between two neighbouring
-- values (measured on a Softube Console 1 Fader Mk I: cc=102 v=62/63, ~5 Hz). A per-control
-- deadband keeps that noise out of the mixer without touching clean controllers.
local lastValue = {}

local eventCount = 0
local stat = { cc = 0, own = 0, human = 0, acted = 0, feedback = 0 }
local lastSent = {}     -- last position we commanded, per control:slot (motor feedback)
local lastAccepted = {} -- last position taken as real input, per control:slot
local settleUntil = {}  -- while the motor is travelling, its own reports are not a hand on the fader

-- The unit reports a fader's physical position and does NOT echo what we send to the motor
-- (measured 2026-11-30). So a value within one step of the position we last commanded is our own
-- doing -- a parked fader's jitter, or the motor arriving -- and must not be written back into the
-- mixer. This replaces touch gating, which silently dropped dirty faders that never report touch.
local SETTLE_EVENTS = 24

local function isOwnPosition(ctrl, idx, value)
    if not ctrl.feedback then return false end
    local key = ctrl.id .. ":" .. idx
    local sent = lastSent[key]
    if not sent then return false end
    local previousAccepted = lastAccepted[key]
    if math.abs(value - sent) <= 3 and previousAccepted == value then return true end
    -- Only while a motor we just addressed is travelling: the fader reports the journey back at us.
    -- A hand grabbing it moves far faster than the motor, so a big jump still counts as input.
    local until_event = settleUntil[key]
    if until_event and eventCount < until_event and math.abs(value - lastSent[key]) <= 12 then
        return true
    end
    return false
end

-- Dirty faders oscillate between two positions (measured: 38 <-> 48, over and over) and emit
-- isolated jumps. Neither is a hand on a fader. A real drag produces a small step every message, and
-- a fast one produces a change that the NEXT message confirms. So: small steps are taken at once,
-- everything bigger must be corroborated by a second message landing near it.
local STEP = 2
local pending = {}   -- key -> { value = n, dir = -1|1 } : a big move waiting for one more message

local function humanValue(ctrl, idx, value)
    local key = ctrl.id .. ":" .. idx
    local previous = lastAccepted[key]
    if not previous then
        lastAccepted[key] = value
        return true
    end
    local delta = value - previous
    if delta == 0 then return false end
    if math.abs(delta) <= STEP then
        lastAccepted[key] = value
        pending[key] = nil
        return true
    end
    local waiting = pending[key]
    if waiting then
        local direction = value - waiting.value
        if direction ~= 0 and (direction > 0) == (waiting.dir > 0) then
            -- the move continued in the same direction: it is a real gesture
            lastAccepted[key] = value
            pending[key] = nil
            dbg("move confirmed " .. key .. " -> " .. value)
            return true
        end
    end
    -- a reversal cancels the candidate: an oscillating dirty fader never survives this
    pending[key] = { value = value, dir = delta > 0 and 1 or -1 }
    return false
end

local function passesDeadband(ctrl, idx, value)
    local deadband = ctrl.deadband
    if not deadband or deadband <= 0 then return true end
    local key = ctrl.id .. ":" .. idx
    local previous = lastValue[key]
    if previous and math.abs(value - previous) <= deadband then return false end
    lastValue[key] = value
    return true
end

-- --- LEDs -----------------------------------------------------------------------------------
-- A control with "led" repaints its own number after every event: the LCXL drops LED writes
-- between events, so painting once at load is not enough.

local shiftHeld = false

local function ledState(state, i)
    if state == "mute" then return mutedState(i) end
    if state == "solo" then return soloState(i) end
    if state == "recarm" then return armedState(i) end
    if state == "shift" then return shiftHeld end
    if state == "always" then return true end
    if state == "never" then return false end
    return nil
end

local function paintLed(ctrl, idx)
    local led = ctrl.led
    if not led then return end
    local state = ledState(led.state, idx)
    if state == nil then return end
    local numbers = led.numbers or ctrl.numbers
    local num = numbers[idx]
    if not num then return end
    local value = state and 127 or 0
    if led.type == "cc" then sendCC(num, value) else sendNote(num, value) end
end

local function paintControl(ctrl, idx)
    if ctrl.numbers[idx] then paintLed(ctrl, idx) end
end

local function paintAll()
    for _, ctrl in ipairs(SPEC.controls) do
        if ctrl.led then
            for idx = 1, #ctrl.numbers do paintControl(ctrl, idx) end
        end
    end
end

-- The native mute mapping toggles the mixer but sends nothing back, so the LED is driven from
-- the track property instead (measured 2026-11-29).
local listening = {}

local function attachLedListeners()
    for _, ctrl in ipairs(SPEC.controls) do
        local state = ctrl.led and ctrl.led.state
        if state == "mute" or state == "recarm" then
            for idx = 1, #ctrl.numbers do
                local key = ctrl.id .. ":" .. idx
                if not listening[key] then
                    local t = trackObj(idx)
                    local property = t and (state == "mute" and t.Mute or t.RecArm)
                    if property then
                        local ok = pcall(function()
                            property:listen(function() paintControl(ctrl, idx) end, "mpct:" .. key)
                        end)
                        if ok then listening[key] = true end
                    end
                end
            end
        end
    end
end

-- --- motor feedback ---------------------------------------------------------------------------
-- Measured 2026-11-30: sending CC 100/102/.../118 moves the matching motorised fader. So the same
-- numbers carry position both ways. Two guards keep that from turning into a feedback loop:
--   * a value that was already sent is not sent again.
-- Touch contact is deliberately NOT consulted: only faders 1, 2 and 6 ever report it, and a press
-- without a release (measured on these dirty sensors) silently blocked feedback on that slot forever.

-- Track proxies are re-created on every read, so object identity is useless as an attachment key
-- (measured 2026-11-30: identity checks re-attached and re-pushed all ten motors every 8 events,
-- which is what pushed back against the user). The track NAME is stable, so that is the key.
local feedbackTrackName = {}   -- key -> track name the listener was attached for

local function pushFader(ctrl, idx)
    local t = trackObj(idx)
    if not t then return end
    local property
    if activeLayer == "send1" then property = t.Send1
    elseif activeLayer == "send2" then property = t.Send2
    elseif activeLayer == "send3" then property = t.Send3
    else property = t.Volume end
    if not property then return end
    local ok, v = try(function() return property.value end)
    if not ok or type(v) ~= "number" then return end
    local key = ctrl.id .. ":" .. idx
    local value = math.floor(v * 127 + 0.5)
    -- The mixer volume does not round-trip to exactly the CC value, so a 1-2 step difference is
    -- rounding, not a change. Chasing it makes the fader twitch under its own correction.
    local previousSent = lastSent[key]
    if previousSent and math.abs(value - previousSent) <= 2 then return end
    lastSent[key] = value
    lastValue[key] = value   -- the incoming echo of this position is absorbed by the deadband too
    stat.feedback = stat.feedback + 1
    settleUntil[key] = eventCount + SETTLE_EVENTS
    -- Measured 2026-11-30: a fader the unit still believes is touched does not accept motor drive
    -- (it just streams its frozen position). Releasing its touch line first re-enables the motor.
    local touch = ctrl.touch_numbers and ctrl.touch_numbers[idx]
    if touch then sendCC(touch, 0) end
    if ctrl.feedback.type == "cc" then
        sendCC(ctrl.numbers[idx], value)
    else
        sendNote(ctrl.numbers[idx], value)
    end
    -- again after: a sensor that re-asserts "touched" quickly would otherwise disable the motor
    -- before it has moved (fader 3 behaves exactly like that)
    if touch then sendCC(touch, 0) end
    dbg("motor " .. key .. " -> " .. value)
end

-- mpc.tracks is empty at OnLoad and only fills once the project has loaded (measured 2026-11-29),
-- so this cannot be a one-shot at load: it runs again on events and on ResetControls until every
-- slot has a listener. That was the reason only fader 1 followed the mixer.
-- Adding or removing a track makes MPC hand out NEW track objects (measured 2026-11-30: listeners on
-- the old objects stop firing, which is why only the first tracks' motors followed). So the check is
-- "is the listener still on the object this slot resolves to", not "did we ever attach".
pushAll = function(ctrl)
    for idx = 1, #ctrl.numbers do pushFader(ctrl, idx) end
end

syncFeedback = function()
    local changed = false
    for _, ctrl in ipairs(SPEC.controls) do
        if ctrl.feedback then
            for idx = 1, #ctrl.numbers do
                local key = ctrl.id .. ":" .. idx
                local name = trackName(idx)
                if name and feedbackTrackName[key] ~= name then
                    local t = trackObj(idx)
                    if t and t.Volume then
                        local ok = pcall(function()
                            t.Volume:listen(function() pushFader(ctrl, idx) end, "mpct:" .. key)
                            if t.Send1 then t.Send1:listen(function() pushFader(ctrl, idx) end, "mpct:" .. key .. "s1") end
                            if t.Send2 then t.Send2:listen(function() pushFader(ctrl, idx) end, "mpct:" .. key .. "s2") end
                            if t.Send3 then t.Send3:listen(function() pushFader(ctrl, idx) end, "mpct:" .. key .. "s3") end
                        end)
                        if ok then
                            feedbackTrackName[key] = name
                            changed = true
                            dbg("feedback (re)attached " .. key .. " -> " .. name)
                            pushFader(ctrl, idx)
                        end
                    end
                end
            end
        end
    end
end

-- --- registration and dispatch ---------------------------------------------------------------

local ccMap, noteMap = {}, {}

local function indexControls()
    for _, ctrl in ipairs(SPEC.controls) do
        for idx, num in ipairs(ctrl.numbers) do
            local entry = { ctrl = ctrl, idx = idx }
            if ctrl.type == "cc" then
                ccMap[num] = entry
            else
                noteMap[num] = entry
            end
        end
    end
end

-- Channels to claim. A mapping names one; "all" is a diagnostic for a unit whose MIDI channel is
-- unknown -- register everything, log what arrives with its channel, then set the real one.
local function claimChannels()
    if SPEC.all_channels then
        local list = {}
        for ch = 0, 15 do list[#list + 1] = ch end
        return list
    end
    return { CH }
end

local function register()
    indexControls()
    local channels = claimChannels()
    for _, ctrl in ipairs(SPEC.controls) do
        for idx, num in ipairs(ctrl.numbers) do
            if ctrl.type == "cc" then
                for _, ch in ipairs(channels) do
                    try(function() M.mappings.script.AddCCToScript(ch, num) end)
                end
            elseif ctrl.native then
                -- native per-track mute: the mixer handles toggle, the note never reaches us
                local ok = try(function()
                    M.mappings.tracks.mutes.AddNoteToTrackMute(channels[1], num, idx - 1)
                end)
                ctrl.native_ok = ok
                if not ok then
                    for _, ch in ipairs(channels) do
                        try(function() M.mappings.script.AddNoteToScript(ch, num) end)
                    end
                end
            else
                for _, ch in ipairs(channels) do
                    try(function() M.mappings.script.AddNoteToScript(ch, num) end)
                end
            end
        end
    end
    if SPEC.shift then
        for _, ch in ipairs(channels) do
            try(function() M.mappings.script.AddNoteToScript(ch, SPEC.shift.note) end)
        end
    end
    dbg("registered " .. tostring(#SPEC.controls) .. " control groups")
end

local function unregister()
    for _, ctrl in ipairs(SPEC.controls) do
        for idx, num in ipairs(ctrl.numbers) do
            if ctrl.type == "cc" then
                try(function() M.mappings.script.RemoveCCToScript(CH, num) end)
            elseif ctrl.native then
                try(function()
                    M.mappings.tracks.mutes.RemoveNoteToTrackMute(CH, num, idx - 1)
                end)
                try(function() M.mappings.script.RemoveNoteToScript(CH, num) end)
            else
                try(function() M.mappings.script.RemoveNoteToScript(CH, num) end)
            end
        end
    end
    if SPEC.shift then
        try(function() M.mappings.script.RemoveNoteToScript(CH, SPEC.shift.note) end)
    end
end

local function setShiftLed(on)
    if not SPEC.shift then return end
    local num = (SPEC.shift.led and SPEC.shift.led.number) or SPEC.shift.note
    local kind = (SPEC.shift.led and SPEC.shift.led.type) or "note"
    if kind == "cc" then sendCC(num, on and 127 or 0) else sendNote(num, on and 127 or 0) end
    dbg("shift=" .. tostring(on))
end

function M.OnLoad()
    if not M.__loaded then
        M.__loaded = true
        register()
    end
    if type(S) == "table" and type(S.register) == "function" then
        pcall(S.register, "C1F", { bankSize = 10 })
        suite_set_bank("C1F", bankOffset)
    end
    lastSelectionIndex = trackSelectedIndex()
    shiftHeld = false
    paintAll()
    attachLedListeners()
    syncFeedback()
    setShiftLed(false)
    dbg("OnLoad done")
end

function M.HandleMIDICC(channel, cc, value)
    stat.cc = stat.cc + 1
    if stat.cc % 500 == 0 then
        dbg("alive events=" .. stat.cc .. " own=" .. stat.own .. " human=" .. stat.human
            .. " acted=" .. stat.acted .. " feedback=" .. stat.feedback)
    end
    noticeSelection()
    eventCount = eventCount + 1
    if eventCount % 8 == 0 then syncFeedback() end
    if eventCount % 2 == 0 then
        for _, ctrl in ipairs(SPEC.controls) do
            if ctrl.feedback then pushAll(ctrl) end
        end
    end
    local entry = ccMap[cc]
    if not entry then return end
    -- The ends of travel are always input: a fader driven to silence or full must be able to reach
    -- the value, even though it sits inside the own-position window on the way down.
    if isOwnPosition(entry.ctrl, entry.idx, value) then stat.own = stat.own + 1; return end
    if entry.ctrl.feedback and not humanValue(entry.ctrl, entry.idx, value) then
        stat.human = stat.human + 1
        return
    end
    if not passesDeadband(entry.ctrl, entry.idx, value) then return end
    -- The fader produced this position, so the motor must not be commanded to it again. This has to
    -- happen BEFORE the action: setVolume fires the property listener synchronously, and that
    -- listener would otherwise push the value straight back at the fader (the "sticky" feel).
    if entry.ctrl.feedback then
        local key = entry.ctrl.id .. ":" .. entry.idx
        lastSent[key] = value
        lastValue[key] = value
        focusSlot = entry.idx
        focusSelectionIndex = trackSelectedIndex()
    end
    if entry.ctrl.press_only and value == 0 then return end
    -- Mute/solo/mode buttons report their STATE (measured: one message per press, 127 then 0),
    -- so the change of value is the gesture. Same value again = nothing happened.
    if entry.ctrl.edge then
        local key = entry.ctrl.id .. ":" .. entry.idx
        if lastSeen[key] == value then return end
        lastSeen[key] = value
    end
    local spec = entry.ctrl.action
    if activeLayer and entry.ctrl.layers and entry.ctrl.layers[activeLayer] then
        spec = entry.ctrl.layers[activeLayer]
    elseif shiftHeld and entry.ctrl.shift then
        spec = entry.ctrl.shift
    end
    if runAction(spec, entry.idx, value) then
        stat.acted = stat.acted + 1
        paintControl(entry.ctrl, entry.idx)
    end
end

function M.HandleMIDINoteOn(channel, note, velocity)
    if velocity == 0 then return end
    dbg("note=" .. tostring(note) .. " v=" .. tostring(velocity) .. " ch=" .. tostring(channel))
    noticeSelection()
    eventCount = eventCount + 1
    if eventCount % 8 == 0 then syncFeedback() end
    if eventCount % 2 == 0 then
        for _, ctrl in ipairs(SPEC.controls) do
            if ctrl.feedback then pushAll(ctrl) end
        end
    end
    if SPEC.shift and note == SPEC.shift.note then
        shiftHeld = true
        setShiftLed(true)
        return
    end
    local entry = noteMap[note]
    if not entry then return end
    if entry.ctrl.native and entry.ctrl.native_ok then return end
    local spec = entry.ctrl.action
    if shiftHeld and entry.ctrl.shift then spec = entry.ctrl.shift end
    if runAction(spec, entry.idx, velocity) then paintControl(entry.ctrl, entry.idx) end
end

function M.HandleMIDINoteOff(channel, note, velocity)
    if SPEC.shift and note == SPEC.shift.note then
        shiftHeld = false
        setShiftLed(false)
    end
end

-- Some units (Softube Console 1, older Faders) speak SysEx rather than CC. Whether MPC dispatches
-- SysEx to a script at all is unverified, so this handler is deliberately tolerant: it accepts
-- either (frame) or (channel, frame) and only reports, never acts. Turn DEBUG on to see it.
function M.HandleMIDISysex(a, b)
    local frame = type(a) == "string" and a or b
    local length = type(frame) == "string" and #frame or -1
    dbg("sysex len=" .. tostring(length) .. " " .. tostring(frame))
end

function M.ResetControls()
    paintAll()
    syncFeedback()
end

function M.OnUnload()
    unregister()
    if type(S) == "table" and type(S.unregister) == "function" then
        pcall(S.unregister, "C1F")
    end
    listening = {}
    feedbackTrackName = {}
    lastSent = {}
    lastValue = {}
    lastAccepted = {}
    pending = {}
    settleUntil = {}
    touchActive = {}
    lastSeen = {}
    activeLayer = nil
    bankOffset = 0
    focusSlot = nil
    focusSelectionIndex = nil
end

