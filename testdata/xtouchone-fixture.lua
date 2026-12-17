-- XTouchOne.lua (test fixture) — surrounding hand-written code, deliberately not a runnable script.
local XT = XTouchOne
local FADER_CC, JOG_CC = 70, 88

local function show(row1)
    local frame = string.char(0xF0, 0x00, 0x20, 0x32, 0x41, 0x4C) .. row1 .. string.char(0xF7)
    pcall(function() return XT.midiOut.SendMIDISysex(frame, 0) end)
end

-- BEGIN MPC-CONTROL BUTTON MAP (regenerated; edit in the MPC Control web app)
local ACTION = {
    [1] = "tapTempo",
    [7] = "undo",
}
-- END MPC-CONTROL BUTTON MAP

local function pushFader(i)
    pcall(function() XT.midiOut.SendMIDICC(0, FADER_CC, i, 0) end)
end

function XT.HandleMIDICC(channel, cc, value)
    local act = ACTION[cc]
    if act and value >= 64 then
        pcall(function() mpc.controlSurface[act].Press(mpc.controlSurface[act]) end)
    end
    pushFader(value)
end
