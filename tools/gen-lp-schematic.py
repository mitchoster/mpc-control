#!/usr/bin/env python3
"""Generate web/lp.svg and controllers/lp.json for the Launchpad Pro MK3 (programmer mode).

One table -> both files, so geometry and hotspots cannot drift. Numbers are Novation's
programmer-mode note numbers (verified on the unit, 2026-12-01):

  8x8 grid    bottom-left 11, +1 per column, +10 per row (11..18, 21..28, ... 81..88)
  right col   19, 29, ... 89   (bottom to top)
  top row     91..98 (CC), logo 99
  left col    80, 70, ... 10  (CC, top to bottom: up, down, clear, duplicate, quantise,
                              fixed length, play, record)
  below       90 (CC), 101..108 (notes, track select), 1..8 (notes, CTRL row)

Surface model: the editor addresses the surface the way the hardware is built — one mapping
control per ROW (or column) of eight, with one number per slot, exactly like the C1F's ten
faders. A hotspot therefore points at its row control (`pad_row3`) and its slot inside that row
(`index` 1..8), plus the row's eight numbers, so the editor can create the whole row from one
click instead of 64 single-pad controls.
"""
import json
import pathlib

CELL, GUT = 76, 4
PITCH = CELL + GUT
GRID_X, GRID_Y = 140, 140

def cell(x, y):
    return x, y, CELL, CELL

hotspots, svg_rects, labels = [], [], []
regions = []


def add(hid, label, control, index, x, y, row_numbers=None, row_label=None, cls="free", fs=None):
    spot = {"id": hid, "label": label, "control": control, "index": index,
            "x": x, "y": y, "w": CELL, "h": CELL}
    if row_numbers is not None:
        spot["row"] = control
        spot["rowNumbers"] = row_numbers
        spot["rowLabel"] = row_label
    hotspots.append(spot)
    svg_rects.append(
        f'<rect class="{cls}-hs" data-hs="{hid}" x="{x}" y="{y}" width="{CELL}" height="{CELL}"/>')
    size = f' font-size="{fs}"' if fs else ""
    labels.append(
        f'<text class="lbl"{size} x="{x + CELL/2}" y="{y + CELL/2 + 4}" text-anchor="middle">{label}</text>')


def region(rid, label, note):
    regions.append({"id": rid, "label": label, "note": note, "hotspots": []})
    return regions[-1]


# ---- 8x8 pad grid, bottom row first -------------------------------------------------------------
pads = region("pads", "8x8 pads", "Bottom-left is note 11, +1 per column, +10 per row.")
for row_index in range(8):
    numbers = [(11 + row_index * 10) + col for col in range(8)]
    control = f"pad_row{row_index + 1}"
    row_label = f"Pad row {row_index + 1} (notes {numbers[0]}-{numbers[-1]})"
    for col, note in enumerate(numbers):
        x = GRID_X + col * PITCH
        y = GRID_Y + (7 - row_index) * PITCH
        add(f"pad-{note}", str(note), control, col + 1, x, y,
            row_numbers=numbers, row_label=row_label, cls="free")
        pads["hotspots"].append(f"pad-{note}")

# ---- right column 19..89, bottom to top ---------------------------------------------------------
side = region("side", "Right column", "One button per pad row, bottom (19) to top (89).")
side_numbers = [19 + row_index * 10 for row_index in range(8)]
for row_index in range(8):
    note = side_numbers[row_index]
    x = GRID_X + 8 * PITCH
    y = GRID_Y + (7 - row_index) * PITCH
    add(f"side-{note}", f"{note}", "side", row_index + 1, x, y,
        row_numbers=side_numbers, row_label="Right column (19-89)", cls="free")
    side["hotspots"].append(f"side-{note}")

# ---- top row 91..98 + logo 99 -------------------------------------------------------------------
top = region("top", "Top row", "CC 91-98 measured on the unit; 99 is the logo button.")
TOP = [("<", "nav_left"), (">", "nav_right"), ("SESSION", "session"), ("NOTE", "note"),
       ("CHORD", "chord"), ("CUSTOM", "custom"), ("SEQ", "sequencer"), ("SAVE", "save")]
# the top row is heterogeneous (each button is its own function), so it stays per-button
for i, (label, control) in enumerate(TOP):
    add(f"top-{91 + i}", label, control, 1, GRID_X + i * PITCH, GRID_Y - PITCH, cls="free", fs=9)
    top["hotspots"].append(f"top-{91 + i}")
add("top-99", "LOGO", "logo", 1, GRID_X + 8 * PITCH, GRID_Y - PITCH, cls="free", fs=9)
top["hotspots"].append("top-99")

# ---- left column: CC 80 top .. 10 bottom --------------------------------------------------------
left = region("left", "Left column",
              "CC 80 at the top down to 10 (up, down, clear, duplicate, quantise, fixed, play, record).")
LEFT = [("UP", 80), ("DOWN", 70), ("CLEAR", 60), ("DUP", 50), ("QUANT", 40),
        ("FIXED", 30), ("PLAY", 20), ("REC", 10)]
# the left column is heterogeneous too: up/down/clear/... are different functions
LEFT_CONTROLS = ["nav_up", "nav_down", "clear", "duplicate", "quantise", "fixed_length", "play", "record"]
for row_index, ((label, cc), control) in enumerate(zip(LEFT, LEFT_CONTROLS)):
    add(f"left-{cc}", label, control, 1, GRID_X - PITCH, GRID_Y + row_index * PITCH, cls="free", fs=9)
    left["hotspots"].append(f"left-{cc}")

# ---- below the grid: 90, track select 101..108, CTRL row 1..8 -----------------------------------
bottom = region("bottom", "Track row and CTRL row",
                "Note 90 at the left, then track select 101-108, then the CTRL row 1-8.")
add("bot-90", "90", "bot90", 1, GRID_X, GRID_Y + 8 * PITCH + GUT, cls="free")
bottom["hotspots"].append("bot-90")

track_numbers = [101 + i for i in range(8)]
for i in range(8):
    note = track_numbers[i]
    add(f"bot-{note}", f"TRK {i + 1}", "track_select", i + 1, GRID_X + (i + 1) * PITCH,
        GRID_Y + 8 * PITCH + GUT, row_numbers=track_numbers,
        row_label="Track select (notes 101-108)", cls="free", fs=9)
    bottom["hotspots"].append(f"bot-{note}")

ctrl_numbers = [1 + i for i in range(8)]
for i in range(8):
    note = ctrl_numbers[i]
    add(f"bot-{note}", str(note), "ctrl", i + 1, GRID_X + (i + 1) * PITCH,
        GRID_Y + 9 * PITCH + 2 * GUT, row_numbers=ctrl_numbers,
        row_label="CTRL row (notes 1-8)", cls="free")
    bottom["hotspots"].append(f"bot-{note}")

WIDTH = GRID_X + 9 * PITCH + 60
HEIGHT = GRID_Y + 9 * PITCH + 2 * GUT + CELL + 60

svg = f'''<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {WIDTH} {HEIGHT}" role="img" aria-label="Launchpad Pro MK3 schematic">
<style>
  .bg {{ fill: #12161c; }}
  .grid {{ fill: #1c232c; stroke: #2a3340; stroke-width: 1.2; }}
  .free {{ fill: #161b22; stroke: #263241; stroke-width: 1.2; stroke-dasharray: 5 4; }}
  .lbl {{ fill: #8fa3b8; font-family: monospace; font-size: 11px; }}
  [data-hs]:hover {{ fill: #24303e; }}
</style>
<rect class="bg" x="0" y="0" width="{WIDTH}" height="{HEIGHT}"/>
{chr(10).join(svg_rects)}
{chr(10).join(labels)}
</svg>
'''

out = pathlib.Path(__file__).resolve().parent.parent
(out / "web/lp.svg").write_text(svg)
(out / "controllers/lp.json").write_text(json.dumps({
    "id": "lp",
    "name": "Novation Launchpad Pro MK3",
    "mode": "generate",
    "mapping": "mapping-lp.json",
    "svg": "lp.svg",
    "reference": "controls/launchpadpro.json",
    "viewbox": [0, 0, WIDTH, HEIGHT],
    "note": ("The editor addresses the surface in rows of eight, the way the hardware is built: "
             "pad_row1..8 (notes 11..88), side (19..89), top (CC 91..99), left (CC 80..10), "
             "track_select (notes 101..108) and ctrl (notes 1..8). Clicking any slot edits its "
             "whole row; a row that is not in the mapping yet is created with all eight numbers "
             "at once."),
    "regions": regions,
    "hotspots": hotspots,
}, indent=1) + "\n")
print(f"lp.svg {WIDTH}x{HEIGHT}, {len(hotspots)} hotspots, {len(regions)} regions")
