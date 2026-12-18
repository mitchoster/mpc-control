# MPC Control

A browser console for MPC controller scripts, running **on the MPC itself**. One static armv7
binary with the UI and the Lua runtime embedded — the device only needs busybox, no python3, no
node, no curl.

It replaces the last three manual steps of the XTouch Map pipeline with buttons:

| Page | Does |
|---|---|
| Ports | reads `/proc/asound/seq/clients`, lists ALSA port names with direction — paste into `input=`/`output=` |
| Controller | pick a controller, click a control on its schematic, edit the action/number in a panel, **Learn** the CC (C1F only), Save, Deploy |
| Advanced | edits the raw `mapping.json`, validates on save, keeps `mapping.json.bak` |
| Deploy | generates the Lua (Go port of `gen.py`), signs `sha256(lua‖salt)` into the `.ini`, writes both into the MPC script folder, re-reads and verifies them, then restarts `acvs` |
| Status | `acvs` state, last 20 `MPCTDBG` / `lua call failed` journal lines, `/data` free space, `/var/tmp/filmstrips` count and size, plus whether the deployed script still matches the mapping |
| Suite | per-device status for S49 MK2 (ALSA/process/systemd/launcher), Console 1 Fader and Launchpad Pro; baked role profiles; confirm-gated `systemctl start/stop/restart s49bridge` with dry-run preview |

Three controllers are wired in, each with its own drawing, hotspots and mapping file:

| id | controller | mapping | deploy |
|---|---|---|---|
| `c1f` | Softube Console 1 Fader Mk I | `mapping.json` | generates the whole script |
| `xt` | Behringer X-Touch One | `mapping-xt.json` | merges one marked button-map region into the hand-written `XTouchOne.lua` |
| `lp` | Novation Launchpad Pro MK3 | `mapping-lp.json` | generates the Row-based 8x8 clip/mixer mapping |

## The X-Touch One is a region merge, not a generated script

`xtouch/XTouchOne.lua` owns the LCD SysEx, the 12-segment display, the motor fader (CC 70), the jog
wheel (CC 88), the shift source (CC 32/64) and a handful of hand-written button cases. Regenerating
that file would delete all of it, so the app only generates its `ACTION` table:

```
-- BEGIN MPC-CONTROL BUTTON MAP (regenerated; edit in the MPC Control web app)
local ACTION = {
    [1] = "tapTempo",
    ...
}
-- END MPC-CONTROL BUTTON MAP
```

A deploy reads the script from the device folder, requires **exactly one** BEGIN/END pair, replaces
only that block with a table sorted by CC, re-signs the `.ini`, keeps `.lua.bak`/`.ini.bak`, and
verifies the checksum from the bytes on disk. Missing markers, duplicated markers, an empty mapping
or a control the table cannot express (anything but `cc` + `mpc_hold`) make it refuse before writing
a byte. Re-signing a script edited outside the app is still the owner's step.

## Build

```sh
./build.sh                 # -> dist/mpc-control-armv7 (+ .sha256)
```

Equivalent by hand:

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 \
  go build -trimpath -ldflags "-s -w" -o dist/mpc-control-armv7 .
```

No local Go? `build.sh` falls back to `golang:1.23-alpine` (tar-stream in, binary streamed back),
`Dockerfile.golang` is the same thing as an image. There is no prebuilt binary in this repo.

## Test

```sh
./tools/test.sh            # go vet + go test ./...
```

- `TestGoldenConsole1Fader` — the generated `.lua`/`.ini` must be **byte-identical** to what
  `gen.py` produced for `controls/console1fader-mk1.json`. Refresh the golden files with
  `./tools/regen-golden.sh` (it also re-copies `engine.lua` from the template).
- `TestBadMappingsAreRejected`, `TestSignRoundTrip`, `TestParsePorts`,
  `TestDeploy*` (end-to-end deploy into a temp folder with `true` as the restart command),
  `TestAuthGate`, plus HTTP tests over `httptest`.
- `TestHotspotCoverage` / `TestHotspotGeometryMatchesSVG` — for every controller, each control in its
  reference mapping is reachable from its schematic, and the SVG's boxes and the hotspot JSON agree.
- `TestRegionsReferenceRealHotspots` / `TestRowHotspotsMatchTheirRow` — a controller's `regions`
  name only real boxes and cover every box exactly once, and a `row` hotspot's slot, numbers and
  label agree with the row it belongs to.
- `TestButtonRegion*` / `TestDeployButtonMap*` — the X-Touch region merge: bytes outside the markers
  stay identical, the table matches the mapping, the checksum covers what landed, and missing /
  duplicated markers, an empty mapping and non-expressible controls refuse without writing.
- `TestXTReferenceMatchesScript` — `controls/xtouchone.json` is exactly the checked-in `ACTION`
  table and claims none of the hand-written CCs (skipped if the VST checkout is not next to the app).
- `TestHoldVerbThreshold` / `TestValidateMpcHold` / `TestMpcHoldRuntime` — `mpc_hold` is Press at
  ≥64 and Release below it; the last one runs the real `engine.lua` under `lua` when installed.
- `TestEditor*` — an editor edit and its undo generate byte-identical Lua, and only the slot number
  is per slot.
- `TestLearn*` — journal parsing (idle fader chatter vs. one press) and the restore-on-timeout /
  restore-on-error paths against a fake device.
- `TestReferenceMappingsCoverEveryHotspotControl` — every hotspot control is either mapped in the
  reference controller JSON or listed as free with a reason.

## The Launchpad Pro MK3 page: the surface as rows

The Launchpad is not ten faders, it is rows of eight. Its controller JSON therefore models the
surface the same way the hardware is built, and the editor edits it that way:

| region | mapping control | numbers |
|---|---|---|
| 8x8 pads | `pad_row1` … `pad_row8` | one row per control: 11–18, 21–28, … 81–88 |
| right column | `side` | CC 19, 29, … 89 |
| top row | per button (`nav_left`, `session`, `sequencer`, …) | CC 91–99 |
| left column | per button (`nav_up`, `clear`, `quantise`, `play`, `record`, …) | CC 80, 70, … 10 |
| track row | `track_select` | CC 101–108 |
| CTRL row | `ctrl` | CC 1–8 |

Rows are homogeneous, so they are *one* control with eight numbers — exactly the C1F's model. The
left column and the top row are not (every button is a different function), so they stay one control
per button. A hotspot carries `row`, `rowNumbers` and `rowLabel`; clicking any pad in an unmapped row
offers to add the whole row in one go, and the region chips above the schematic count what is bound.

Reference mapping (`controls/launchpadpro.json`, offline only — generator-validated, not run on a unit):

| group | action |
|---|---|
| `<` `>` / up, down | cursor left/right/up/down |
| session / note / chord / custom / sequencer | `arrange` / `keyboardControl` / `chord` / `stop` / `sequence` |
| clear / quantise / fixed length / play / record | `erase` / `quantizeApply` / `fullLevel` / `playStart` / `record` |
| track select (CC 101-108) | `focus_track` (pan/volume target) |
| CTRL row (CC 1-8) / side column (CC 19-89) | `track_mute` / `track_solo` for tracks 1-8 (function buttons, not pads) |
| save, duplicate, logo | `none`: no known MPC counterpart |
| 8x8 pads, note 90 | **not claimed** — pads stay pads (owner decision); note 90 has no known function |

Clip launch cannot be expressed in a generated mapping; it stays in `Lab/launchpad-clips/LaunchpadClips.lua`.
CC buttons use `press_only` (the unit sends real press/release). `TestReferenceMappingsCoverEveryHotspotControl`
fails when a hotspot control is neither mapped nor listed as free with a reason. The Console 1 Fader reference
binds every hotspot except `display_auto`, `load_strip` and `assign_tracks` (CC numbers never captured — use Learn).

Regenerate both files from the one table with `python3 tools/gen-lp-schematic.py`; the geometry test
fails if the SVG and the JSON drift.

## Verified on the unit (2026-12-17/18)

- Deployed on a Live II (MPC OS 3.11.0.12) and active on `:8099`.
- Console 1 Fader: faders, sends, pan, mute/solo, banking and transport verified; undo/redo
  (Solo/OK = undo, Shift+Solo/OK = redo; Mute/Cancel = redo, Shift+Mute/Cancel = undo) and
  pan-ring feedback (CC 120) confirmed by the owner.
- Console 1 Fader known limitation: strip-key LEDs are mapped as `momentary`, but the hardware
  still latches them on press/release. The momentary behaviour is not working; parked.
- Launchpad Pro MK3 reference mapping corrected to CC types for right column, track select and
  CTRL row (the unit sends CCs, not notes). Actual clip/scene launching remains in the
  hand-written `LaunchpadClips.lua` (separate `mpc-controller-scripts` repo).

## Install on the MPC

```sh
DEVICE=root@<mpc-ip> ./tools/deploy-dev.sh      # binary + salt into /data/mpc-control
```

The script copies only; it starts and restarts nothing. Then:

```sh
ssh "${DEVICE:?set DEVICE to root@<mpc-ip>}" '/data/mpc-control/mpc-control -addr 0.0.0.0:8099'
# or as a runtime unit (/ is read-only, so /etc is not an option):
scp mpc-control.service "${DEVICE:?set DEVICE to root@<mpc-ip>}":/run/systemd/system/
ssh "${DEVICE:?set DEVICE to root@<mpc-ip>}" 'systemctl daemon-reload && systemctl enable --now mpc-control'
```

Open `http://<mpc-ip>:8099/`. Runtime paths, all overridable by flag:
`/data/mpc-control` (config), `/media/az01-internal-sd/MPC Documents/Devices` (scripts),
`/data/mpc-control/salt.private` (36 bytes, never bundled, never invented).

The salt has to be there before the first Deploy — if it is missing, Deploy fails and says so,
without writing anything.

## API

| Method | Path | |
|---|---|---|
| GET | `/` | embedded UI |
| GET | `/api/ports` | parsed sequencer clients |
| GET | `/api/controllers` | the controller list: id, name, mode, mapping file, svg, hotspots |
| GET | `/api/mapping?controller=<id>` | that controller's mapping verbatim (404 if absent) |
| PUT | `/api/mapping?controller=<id>` | validate, save, keep previous as `.bak` |
| POST | `/api/mapping/validate` | validate only |
| GET | `/api/mapping/example?controller=<id>` | that controller's reference mapping |
| POST | `/api/deploy?controller=<id>` | generate/merge → sign → write → verify → restart, per-step JSON |
| GET | `/api/status` | acvs, journal, disk, filmstrips, deploy drift |
| GET | `/api/actions` | action names, docs, and which argument (if any) each takes |
| GET | `/api/controller[?controller=<id>]` | hotspot metadata for one controller (default `c1f`) |
| GET | `/c1f.svg`, `/xt.svg`, `/lp.svg` | the schematics, as SVG |
| POST | `/api/learn` | `{control,index,controller?,timeout_seconds?}` → swap in a probe script, return `{cc,value,channel,elapsed_ms}`, always restore the mapping; C1F only |
| GET | `/api/config` | paths and version |
| GET | `/api/suite/status` | controller suite status: S49 MK2 (ALSA/process/systemd/launcher), Console 1 Fader, Launchpad Pro |
| GET | `/api/suite/profiles` | baked suite role profiles (static, no runtime mode switch) |
| POST | `/api/suite/s49/service` | `{action: start\|stop\|restart, confirm?: bool}` → confirm-gated `systemctl` on the `s49bridge` unit; default is a dry run |

`controller` defaults to `c1f`, so every pre-X-Touch call keeps working. Writes are `POST`/`PUT`
only and refuse any mapping that fails validation.

## Auth

Optional HTTP Basic auth from `<config>/passwd`, one `user:secret` or `user:sha256:<hex>` per line.
Absent or empty file = no auth, and the file is re-read per request, so no restart is needed.
This is a LAN tool on a device with no TLS: treat it like an unauthenticated admin console and
keep it on a trusted network.

## Learn, and why it swaps the script

The MPC only dispatches MIDI for numbers the running script has claimed, so nothing can listen
passively. `POST /api/learn` saves the current mapping, builds and signs a 40-line probe that claims
all 128 CCs and notes on the mapping's channel, deploys it, restarts `acvs`, and reads the journal
for `LEARN cc=… v=… ch=…` lines. The user's generated `.lua`/`.ini` are built *before* anything is
written, and a deferred restore rewrites them and restarts `acvs` again on success, timeout or
error. One learn runs at a time; without the 36-byte salt it refuses to start.

Learn replaces the whole running script, so it is refused for the X-Touch One
(`controller: "xt"` → 409): its display, jog and motor code is hand-written and cannot be rebuilt
from a mapping. Read a button's CC from `XTouchOne.lua` instead.

## Deliberately not in v1

Boot persistence (the runtime unit dies with a reboot; a boot hook into the existing
`/data/mpc-addons` launch path is the v2 job), multiple saved mappings/profiles, undo of a deploy,
live MIDI monitoring, HTTPS.

## Licence

MIT — see `LICENSE`. No Akai code, binaries or assets are included. Hardware product names are
used only to describe what the app talks to.
