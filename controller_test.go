package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func referenceMapping(t *testing.T) *Value {
	t.Helper()
	data, err := os.ReadFile("testdata/console1fader-mk1.json")
	if err != nil {
		t.Fatal(err)
	}
	mapping, err := DecodeJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	return mapping
}

func referenceMappingAt(t *testing.T, path string) *Value {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	mapping, err := DecodeJSON(data)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return mapping
}

// Every control in a controller's reference mapping must be reachable by clicking its schematic —
// and for a grouped control (10 faders, 10 mute buttons, ...) every slot needs its own hotspot.
func TestHotspotCoverage(t *testing.T) {
	if len(controllerList) < 2 {
		t.Fatalf("expected at least the c1f and xt controllers, got %d", len(controllerList))
	}
	for _, c := range controllerList {
		t.Run(c.ID, func(t *testing.T) {
			if c.Reference == "" {
				t.Fatalf("%s declares no reference mapping", c.ID)
			}
			mapping := referenceMappingAt(t, c.Reference)
			controls, _ := mapping.Get("controls")
			if !controls.IsArray() || len(controls.Arr) == 0 {
				t.Fatalf("%s: reference mapping has no controls", c.Reference)
			}
			for _, control := range controls.Arr {
				id, _ := control.Get("id")
				numbers, _ := control.Get("numbers")
				if !id.IsString() || !numbers.IsArray() {
					t.Fatalf("%s: malformed control %+v", c.ID, control)
				}
				if !c.coveredControl(id.Str, len(numbers.Arr)) {
					t.Fatalf("%s: control %q has %d slots but not every slot has a hotspot",
						c.ID, id.Str, len(numbers.Arr))
				}
			}
			// A hotspot that names a control the mapping does not have is fine (the editor creates
			// those), but two hotspots must never address the same slot.
			unique := map[string]bool{}
			for _, h := range c.Hotspots {
				key := h.Control + "/" + strconv.Itoa(h.Index)
				if unique[key] {
					t.Fatalf("%s: two hotspots address the same slot %s", c.ID, key)
				}
				unique[key] = true
			}
		})
	}
}

var svgHotspot = regexp.MustCompile(`<rect\s+class="[a-z0-9]+-hs"\s+data-hs="([^"]+)"\s+x="([0-9.]+)"\s+y="([0-9.]+)"\s+width="([0-9.]+)"\s+height="([0-9.]+)"`)
var svgViewbox = regexp.MustCompile(`viewBox="0 0 ([0-9.]+) ([0-9.]+)"`)

// The drawing carries the clickable boxes and the JSON carries their meaning. They are authored
// separately, so this test is the thing that keeps them on top of each other — for every controller.
func TestHotspotGeometryMatchesSVG(t *testing.T) {
	for _, c := range controllerList {
		t.Run(c.ID, func(t *testing.T) {
			if len(c.svgData) == 0 {
				t.Fatalf("%s has no embedded drawing", c.ID)
			}
			shapes := map[string][4]float64{}
			for _, m := range svgHotspot.FindAllStringSubmatch(string(c.svgData), -1) {
				var box [4]float64
				for i := 0; i < 4; i++ {
					box[i], _ = strconv.ParseFloat(m[i+2], 64)
				}
				if _, dup := shapes[m[1]]; dup {
					t.Fatalf("%s: svg has two hotspots with id %q", c.ID, m[1])
				}
				shapes[m[1]] = box
			}
			if len(shapes) != len(c.Hotspots) {
				t.Fatalf("%s: svg has %d hotspots, controller has %d", c.ID, len(shapes), len(c.Hotspots))
			}
			for _, h := range c.Hotspots {
				box, ok := shapes[h.ID]
				if !ok {
					t.Fatalf("%s: hotspot %q is in the JSON but not drawn in %s", c.ID, h.ID, c.SVG)
				}
				want := [4]float64{h.X, h.Y, h.W, h.H}
				for i := range box {
					if box[i] != want[i] {
						t.Fatalf("%s: hotspot %q geometry differs: svg %v, json %v", c.ID, h.ID, box, want)
					}
				}
				if h.X < 0 || h.Y < 0 || h.X+h.W > c.Viewbox[2] || h.Y+h.H > c.Viewbox[3] {
					t.Fatalf("%s: hotspot %q is outside the viewBox %v", c.ID, h.ID, c.Viewbox)
				}
			}
			vb := svgViewbox.FindStringSubmatch(string(c.svgData))
			if vb == nil {
				t.Fatalf("%s: the drawing has no viewBox", c.ID)
			}
			if got := vb[1] + " " + vb[2]; got != strconv.FormatFloat(c.Viewbox[2], 'f', 0, 64)+" "+
				strconv.FormatFloat(c.Viewbox[3], 'f', 0, 64) {
				t.Fatalf("%s: svg viewBox %q does not match the JSON %v", c.ID, got, c.Viewbox)
			}
		})
	}
}

func TestControllerEndpoint(t *testing.T) {
	srv, _ := newTestServer(t)

	res, body := do(t, "GET", srv.URL+"/api/controller", "")
	if res.StatusCode != 200 {
		t.Fatalf("GET /api/controller = %d: %s", res.StatusCode, body)
	}
	var c Controller
	if err := json.Unmarshal(body, &c); err != nil {
		t.Fatal(err)
	}
	if c.ID != "c1f" || len(c.Hotspots) == 0 || c.SVGURL != "/c1f.svg" {
		t.Fatalf("unexpected controller payload: %s", body)
	}
	if _, ok := c.hotspotFor("fader", 5); !ok {
		t.Fatalf("fader 5 is not addressable")
	}

	res, body = do(t, "GET", srv.URL+"/c1f.svg", "")
	if res.StatusCode != 200 {
		t.Fatalf("GET /c1f.svg = %d", res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "image/svg+xml") {
		t.Fatalf("svg content-type = %q", ct)
	}
	if !strings.Contains(string(body), `data-hs="fader-1"`) {
		t.Fatalf("served svg has no hotspots")
	}
	if res, _ := do(t, "POST", srv.URL+"/api/controller", ""); res.StatusCode != 405 {
		t.Fatalf("POST /api/controller = %d, want 405", res.StatusCode)
	}
}

func TestControllersListEndpoint(t *testing.T) {
	srv, _ := newTestServer(t)

	res, body := do(t, "GET", srv.URL+"/api/controllers", "")
	if res.StatusCode != 200 {
		t.Fatalf("GET /api/controllers = %d: %s", res.StatusCode, body)
	}
	var payload struct {
		Controllers []Controller `json:"controllers"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Controllers) != len(controllerList) {
		t.Fatalf("expected %d controllers, got %d: %s", len(controllerList), len(payload.Controllers), body)
	}
	byID := map[string]Controller{}
	for _, c := range payload.Controllers {
		byID[c.ID] = c
	}
	c1f, xt := byID["c1f"], byID["xt"]
	if c1f.Mode != modeGenerate || c1f.Mapping != "mapping.json" {
		t.Fatalf("c1f: %+v", c1f)
	}
	if xt.Mode != modeRegion || xt.Mapping != "mapping-xt.json" || xt.SVGURL != "/xt.svg" {
		t.Fatalf("xt: %+v", xt)
	}
	if len(xt.Hotspots) == 0 || xt.Note == "" {
		t.Fatalf("xt carries no hotspots or no note: %+v", xt)
	}
	if _, ok := xt.hotspotFor("undo", 1); !ok {
		t.Fatalf("the F1/undo button is not addressable")
	}

	res, body = do(t, "GET", srv.URL+"/xt.svg", "")
	if res.StatusCode != 200 {
		t.Fatalf("GET /xt.svg = %d", res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "image/svg+xml") {
		t.Fatalf("xt.svg content-type = %q", ct)
	}
	if !strings.Contains(string(body), `data-hs="hs-undo"`) {
		t.Fatalf("served X-Touch svg has no hotspots")
	}
	if res, body := do(t, "GET", srv.URL+"/api/controller?controller=xt", ""); res.StatusCode != 200 ||
		!strings.Contains(string(body), `"id": "xt"`) && !strings.Contains(string(body), `"id": "lp"`) {
		t.Fatalf("GET /api/controller?controller=xt = %d: %s", res.StatusCode, body)
	}
	if res, _ := do(t, "GET", srv.URL+"/api/controllers?controller=xt", ""); res.StatusCode != 200 {
		t.Fatalf("the list endpoint ignores its query parameter")
	}
	if res, _ := do(t, "POST", srv.URL+"/api/controllers", ""); res.StatusCode != 405 {
		t.Fatalf("POST /api/controllers = %d, want 405", res.StatusCode)
	}
}

// Each controller owns its mapping file: saving the X-Touch map must not touch mapping.json.
func TestControllersKeepSeparateMappings(t *testing.T) {
	srv, cfg := newTestServer(t)
	if res, _ := do(t, "GET", srv.URL+"/api/mapping?controller=xt", ""); res.StatusCode != 404 {
		t.Fatalf("mapping-xt.json should not exist yet, got %d", res.StatusCode)
	}
	reference := string(mustRead(t, xtMappingFile))

	res, body := do(t, "PUT", srv.URL+"/api/mapping?controller=xt", reference)
	if res.StatusCode != 200 {
		t.Fatalf("PUT mapping-xt.json = %d: %s", res.StatusCode, body)
	}
	if _, err := os.Stat(filepath.Join(cfg.ConfigDir, "mapping-xt.json")); err != nil {
		t.Fatalf("the X-Touch mapping was not written: %v", err)
	}
	if _, err := os.Stat(cfg.MappingPath()); !os.IsNotExist(err) {
		t.Fatalf("saving the X-Touch mapping wrote the C1F mapping.json")
	}
	if res, _ := do(t, "GET", srv.URL+"/api/mapping?controller=xt", ""); res.StatusCode != 200 {
		t.Fatalf("the saved X-Touch mapping cannot be read back")
	}
	if res, _ := do(t, "GET", srv.URL+"/api/mapping", ""); res.StatusCode != 404 {
		t.Fatalf("the C1F mapping should still be absent")
	}
	if res, body := do(t, "PUT", srv.URL+"/api/mapping?controller=nope", reference); res.StatusCode != 400 {
		t.Fatalf("unknown controller PUT = %d: %s", res.StatusCode, body)
	}
	if res, _ := do(t, "POST", srv.URL+"/api/deploy?controller=nope", ""); res.StatusCode != 400 {
		t.Fatalf("unknown controller deploy = %d, want 400", res.StatusCode)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// A region groups hotspots the way the hardware is built (pad rows, side column, ...). The editor
// renders one chip per region, so a region that names a hotspot that does not exist, or a hotspot
// claimed by two regions, would show a wrong count.
func TestRegionsReferenceRealHotspots(t *testing.T) {
	for _, c := range controllerList {
		t.Run(c.ID, func(t *testing.T) {
			byID := map[string]Hotspot{}
			for _, h := range c.Hotspots {
				byID[h.ID] = h
			}
			seen := map[string]string{}
			for _, r := range c.Regions {
				if r.ID == "" || r.Label == "" {
					t.Fatalf("%s: region without id or label: %+v", c.ID, r)
				}
				if len(r.Hotspots) == 0 {
					t.Fatalf("%s: region %q lists no hotspots", c.ID, r.ID)
				}
				for _, id := range r.Hotspots {
					if _, ok := byID[id]; !ok {
						t.Fatalf("%s: region %q names hotspot %q, which does not exist", c.ID, r.ID, id)
					}
					if other, dup := seen[id]; dup {
						t.Fatalf("%s: hotspot %q is in regions %q and %q", c.ID, id, other, r.ID)
					}
					seen[id] = r.ID
				}
			}
			if len(c.Regions) > 0 && len(seen) != len(c.Hotspots) {
				t.Fatalf("%s: %d hotspots but regions cover %d — every box needs a region",
					c.ID, len(c.Hotspots), len(seen))
			}
		})
	}
}

// A row hotspot carries the whole row's numbers, so one click can create the complete control.
// The number at its slot must match the row, and the row id must equal the control it addresses.
func TestRowHotspotsMatchTheirRow(t *testing.T) {
	for _, c := range controllerList {
		t.Run(c.ID, func(t *testing.T) {
			for _, h := range c.Hotspots {
				if h.Row == "" {
					continue
				}
				if h.Row != h.Control {
					t.Fatalf("%s: hotspot %q says row %q but addresses control %q", c.ID, h.ID, h.Row, h.Control)
				}
				if len(h.RowNumbers) < 2 {
					t.Fatalf("%s: hotspot %q has row %q with %d numbers", c.ID, h.ID, h.Row, len(h.RowNumbers))
				}
				if h.Index < 1 || h.Index > len(h.RowNumbers) {
					t.Fatalf("%s: hotspot %q slot %d outside row of %d", c.ID, h.ID, h.Index, len(h.RowNumbers))
				}
				if h.RowLabel == "" {
					t.Fatalf("%s: hotspot %q has a row but no rowLabel", c.ID, h.ID)
				}
				want, _ := strconv.Atoi(h.Label)
				if want != 0 && want != h.RowNumbers[h.Index-1] {
					t.Fatalf("%s: hotspot %q labels %d but row slot %d is %d",
						c.ID, h.ID, want, h.Index, h.RowNumbers[h.Index-1])
				}
			}
		})
	}
}
