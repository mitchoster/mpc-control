#!/usr/bin/env python3
"""Author the X-Touch One schematic and its hotspot table from one table.

    python3 tools/gen-xt-schematic.py

Writes web/xt.svg and controllers/xt.json. Both are checked in; this script exists because the
drawing and the hotspot metadata must agree to the pixel and are otherwise easy to drift apart by
hand. Only the buttons that carry an mpc_hold control get a hotspot: the fader, LED ring, jog wheel,
LCD, segments, shift source and the hand-written MUTE/SOLO/RECARM/SELECT/MASTER/PRESET/SCRUB cases
are drawn (so the schematic looks like the unit) but address nothing.

Coordinates are SVG user units of the viewBox below. A hotspot rect reuses the exact geometry of the
button it sits on; TestHotspotGeometryMatchesSVG compares both files.
"""
import json
import pathlib

HERE = pathlib.Path(__file__).resolve().parent.parent
VIEWBOX = (0, 0, 1200, 640)

# label, controlSurface name (empty = hand-written, no hotspot), CC
CHANNEL_ROW = [
    ("BPM / TIME", "tapTempo", 1),
    ("MASTER", "", 2),
    ("SELECT", "", 3),
    ("MUTE", "", 4),
    ("SOLO", "", 5),
    ("REC ARM", "", 6),
]
F_ROW = [
    ("F1", "undo", 7),
    ("F2", "arrange", 8),
    ("F3", "sampler", 9),
    ("F4", "sequence", 10),
    ("F5", "program", 11),
    ("F6", "browser", 12),
]
FUNCTION_ROW = [
    ("MARKER", "locate", 13),
    ("NUDGE", "quantizeApply", 14),
    ("CYCLE", "loopOn", 15),
    ("DROP", "overdub", 16),
    ("REPLACE", "tcOnOff", 17),
    ("CLICK", "metronome", 18),
    ("T SOLO", "padMute", 19),
]
TRANSPORT_ROW = [
    ("REW", "barBack", 20),
    ("FWD", "barForward", 21),
    ("STOP", "stop", 22),
    ("PLAY", "playStart", 23),
    ("REC", "record", 24),
]
NAV_ROW = [
    ("BANK <", "trackDec", 25),
    ("BANK >", "trackInc", 26),
    ("PREV", "", 27),
    ("NEXT", "", 28),
]
ARROWS = [
    ("UP", "cursorUp", 30, 735, 404),
    ("LEFT", "cursorLeft", 31, 630, 448),
    ("SHIFT", "", 32, 735, 448),
    ("RIGHT", "cursorRight", 33, 840, 448),
    ("DOWN", "cursorDown", 34, 735, 492),
]

NOTE = ("Only the button map is editable here. The LCD SysEx, the 12-segment display, the motor "
        "fader (CC 70), the jog wheel (CC 88), the shift source (CC 32/64) and the hand-written "
        "MUTE/SOLO/RECARM/SELECT/MASTER/PRESET/SCRUB cases stay in XTouchOne.lua and are never "
        "regenerated.")


def row(items, x0, y, w, h, gap):
    """One horizontal row: (label, control, cc, x, y, w)."""
    out = []
    for i, (label, control, cc) in enumerate(items):
        out.append((label, control, cc, x0 + i * (w + gap), y, w, h))
    return out


def buttons():
    out = []
    out += row(CHANNEL_ROW, 440, 56, 112, 36, 8)
    out += row(F_ROW, 440, 124, 112, 36, 8)
    out += row(FUNCTION_ROW, 440, 192, 94, 36, 8)
    out += row(TRANSPORT_ROW, 440, 260, 128, 44, 12)
    out += row(NAV_ROW, 440, 338, 128, 36, 12)
    for label, control, cc, x, y in ARROWS:
        out.append((label, control, cc, x, y, 90, 36))
    return out


HEAD = """<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1200 640" role="img"
     aria-label="X-Touch One schematic">
<style>
  .xt-bg { fill: #12161c; stroke: #2a3340; stroke-width: 1.5; }
  .xt-panel { fill: #151a21; stroke: #2a3340; stroke-width: 1.2; }
  .xt-lcd { fill: #0d1a14; stroke: #24402c; }
  .xt-seg { fill: #101b13; stroke: #24402c; }
  .xt-btn { fill: #1c232c; stroke: #2a3340; }
  .xt-btn-ghost { fill: #161b22; stroke: #263241; }
  .xt-hs { cursor: pointer; }
  .xt-rail { fill: #0b0e13; stroke: #2a3340; }
  .xt-cap { fill: #2b3644; stroke: #46566a; }
  .xt-ring { fill: none; stroke: #2f7d4f; stroke-width: 3; }
  .xt-wheel { fill: #151a21; stroke: #46566a; stroke-width: 2; }
  .xt-wheel-in { fill: #0b0e13; stroke: #3d4b5c; stroke-width: 1.5; }
  .xt-txt { fill: #d7dee8; font-family: system-ui, -apple-system, "Segoe UI", Roboto, sans-serif;
            text-anchor: middle; pointer-events: none; }
  .xt-dim-txt { fill: #6b7887; font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
                font-size: 10px; text-anchor: middle; letter-spacing: .06em; pointer-events: none; }
  .xt-hint { fill: #8b98a8; font-family: system-ui, -apple-system, "Segoe UI", Roboto, sans-serif;
             font-size: 12px; pointer-events: none; }
  .xt-head { fill: #8b98a8; font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
             font-size: 10px; letter-spacing: .12em; pointer-events: none; }
</style>
"""


def esc(s):
    return s.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")


def render():
    hotspots = []
    out = [HEAD]
    out.append(f'<rect class="xt-bg" x="10" y="12" width="{VIEWBOX[2] - 20}" height="{VIEWBOX[3] - 24}" rx="16"/>')

    # --- display + left section (all hand-written) ---
    out.append('<rect class="xt-lcd" x="40" y="38" width="252" height="58" rx="6"/>')
    out.append('<text class="xt-dim-txt" x="166" y="72">LCD · 7 + 7</text>')
    out.append('<rect class="xt-seg" x="304" y="38" width="118" height="58" rx="6"/>')
    out.append('<text class="xt-dim-txt" x="363" y="72">12 SEG</text>')

    out.append('<circle class="xt-ring" cx="118" cy="170" r="44"/>')
    out.append('<circle class="xt-wheel-in" cx="118" cy="170" r="26"/>')
    out.append('<rect class="xt-rail" x="110" y="232" width="16" height="210" rx="6"/>')
    out.append('<rect class="xt-cap" x="90" y="320" width="56" height="28" rx="5"/>')
    out.append('<text class="xt-dim-txt" x="118" y="466">MOTOR FADER</text>')
    out.append('<text class="xt-dim-txt" x="118" y="480">CC 70</text>')

    out.append('<circle class="xt-wheel" cx="300" cy="250" r="78"/>')
    out.append('<circle class="xt-wheel-in" cx="300" cy="250" r="50"/>')
    out.append('<text class="xt-dim-txt" x="300" y="344">JOG · CC 88</text>')

    out.append('<rect class="xt-panel" x="60" y="500" width="230" height="70" rx="10"/>')
    out.append('<text class="xt-hint" x="175" y="528" style="text-anchor:middle">FOOT SWITCH</text>')
    out.append('<text class="xt-dim-txt" x="175" y="548">SHIFT · CC 64</text>')

    # --- section headers ---
    for text, y in (("CHANNEL", 44), ("F1 – F6", 112), ("FUNCTION", 180),
                    ("TRANSPORT", 248), ("NAV", 326), ("ARROWS", 392)):
        out.append(f'<text class="xt-head" x="440" y="{y}">{esc(text)}</text>')

    # --- buttons ---
    for label, control, cc, x, y, w, h in buttons():
        cls = "xt-btn" if control else "xt-btn-ghost"
        out.append(f'<rect class="{cls}" x="{x}" y="{y}" width="{w}" height="{h}" rx="6"/>')
        tcls = "xt-txt" if control else "xt-dim-txt"
        size = " font-size=\"11px\"" if control else ""
        out.append(f'<text class="{tcls}" x="{x + w / 2}" y="{y + h / 2 + 4}"{size}>{esc(label)}</text>')
        if control:
            hs = f"hs-{control}"
            out.append(f'<rect class="xt-hs" data-hs="{hs}" x="{x}" y="{y}" width="{w}" height="{h}" fill="transparent"/>')
            hotspots.append({
                "id": hs, "label": label, "control": control, "index": 1,
                "x": x, "y": y, "w": w, "h": h,
            })

    out.append('<text class="xt-dim-txt" x="440" y="586" style="text-anchor:start">'
               'GREY = HAND-WRITTEN LUA · NOT EDITABLE HERE</text>')
    out.append("</svg>\n")
    return "\n".join(out), hotspots


def main():
    svg, hotspots = render()
    (HERE / "web" / "xt.svg").write_text(svg)

    doc = {
        "id": "xt",
        "name": "Behringer X-Touch One",
        "note": NOTE,
        "mode": "region",
        "mapping": "mapping-xt.json",
        "reference": "controls/xtouchone.json",
        "viewbox": list(VIEWBOX),
        "svg": "xt.svg",
        "hotspots": hotspots,
    }
    (HERE / "controllers" / "xt.json").write_text(json.dumps(doc, indent=2) + "\n")
    print(f"wrote web/xt.svg and controllers/xt.json ({len(hotspots)} hotspots)")


if __name__ == "__main__":
    main()
