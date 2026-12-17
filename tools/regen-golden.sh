#!/bin/sh
# Refresh the byte-identity golden files from the python pipeline, which stays the source of truth.
#
#   ./tools/regen-golden.sh && ./tools/test.sh
#
# On a mismatch, first check whether engine.lua changed in the template: copy it over
# (engine.lua here is a verbatim copy) and regenerate.
set -eu
cd "$(dirname "$0")/.."
TEMPLATE="../VST/XTouch Map/template"
[ -f "$TEMPLATE/gen.py" ] || { echo "template not found at $TEMPLATE" >&2; exit 1; }
cp "$TEMPLATE/engine.lua" engine.lua
python3 "$TEMPLATE/gen.py" testdata/console1fader-mk1.json -o testdata >/dev/null
echo "refreshed testdata/Console1FaderMk1.lua and .ini from $TEMPLATE/gen.py"
sha256sum testdata/Console1FaderMk1.lua testdata/Console1FaderMk1.ini
