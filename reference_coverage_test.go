package main

import (
	"strings"
	"testing"
)

// Controls that a reference mapping deliberately does not claim, with the reason. A hotspot control
// must either be in the reference mapping or be listed here, so nothing is left out silently.
var referenceFree = map[string]map[string]string{
	"lp": {
		"bot90": "no known function; unmeasured",
	},
	"c1f": {
		"display_auto":  "CC number never captured (use Learn)",
		"load_strip":    "CC number never captured (use Learn)",
		"assign_tracks": "CC number never captured (use Learn)",
	},
}

func init() {
	for i := 1; i <= 8; i++ {
		referenceFree["lp"]["pad_row"+string(rune('0'+i))] = "pads stay pads (owner decision); clip launch lives in LaunchpadClips.lua"
	}
}

func TestReferenceMappingsCoverEveryHotspotControl(t *testing.T) {
	for _, id := range []string{"lp", "c1f"} {
		c, ok := controllerByID(id)
		if !ok {
			t.Fatalf("controller %s missing", id)
		}
		mapping := referenceMappingAt(t, c.Reference)
		controls, _ := mapping.Get("controls")
		mapped := map[string]int{}
		for _, control := range controls.Arr {
			cid, _ := control.Get("id")
			numbers, _ := control.Get("numbers")
			mapped[cid.Str] = len(numbers.Arr)
		}
		slots := map[string]int{}
		for _, h := range c.Hotspots {
			slots[h.Control]++
		}
		for control, n := range slots {
			if _, free := referenceFree[id][control]; free {
				if _, both := mapped[control]; both {
					t.Errorf("%s: %s is listed as free but is mapped", id, control)
				}
				continue
			}
			if mapped[control] != n {
				t.Errorf("%s: control %q has %d hotspots but %d mapped slots (map it or list it as free with a reason)",
					id, control, n, mapped[control])
			}
		}
		for control := range referenceFree[id] {
			if slots[control] == 0 {
				t.Errorf("%s: free control %q has no hotspot", id, control)
			}
		}
	}
	if !strings.Contains(string(lpExampleMapping), "pads stay pads") {
		t.Error("lp reference comment must document the unclaimed pad grid")
	}
}
