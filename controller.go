package main

// The controller schematics: one authored SVG plus one hotspot table per controller.
//
// Two controllers live here and they deploy differently:
//
//   * c1f (Console 1 Fader Mk I) — the mapping generates the whole script (mapping.go / Deploy).
//   * xt  (Behringer X-Touch One) — the script is hand-written and owns the LCD SysEx, the
//     12-segment display and the motor fader. Only its marked ACTION table is generated, by
//     region.go / DeployButtonMap. Its mapping lives in mapping-xt.json, so switching controllers in
//     the UI can never write one surface's mapping over the other's.
//
// The UI never guesses where a control is. Each web/<id>.svg carries every hotspot as an invisible
// <rect data-hs="...">, and controllers/<id>.json carries the metadata for the same id (control,
// slot index, label, geometry). TestHotspotGeometryMatchesSVG fails if the two drift apart, and
// TestHotspotCoverage fails if a control in the controller's reference mapping has no hotspot.

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"path/filepath"
)

//go:embed web/c1f.svg
var c1fSVG []byte

//go:embed web/xt.svg
var xtSVG []byte

//go:embed web/lp.svg
var lpSVG []byte

//go:embed controllers/c1f.json
var c1fHotspotJSON []byte

//go:embed controllers/xt.json
var xtHotspotJSON []byte

//go:embed controllers/lp.json
var lpHotspotJSON []byte

// Deploy modes. modeGenerate writes a whole script; modeRegion replaces one marked table inside a
// hand-written script.
const (
	modeGenerate = "generate"
	modeRegion   = "region"
)

// Hotspot is one clickable box on the schematic. Control is the mapping control id it addresses
// ("fader", "tapTempo", ...); Index is the 1-based slot inside that control's numbers list.
type Hotspot struct {
	ID      string  `json:"id"`
	Label   string  `json:"label"`
	Control string  `json:"control"`
	Index   int     `json:"index"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	W       float64 `json:"w"`
	H       float64 `json:"h"`

	// Row hotspots describe a whole row of the surface (pads, side column, ...): the mapping
	// control that row addresses, its eight numbers and a human label. Empty for single buttons.
	Row        string `json:"row,omitempty"`
	RowNumbers []int  `json:"rowNumbers,omitempty"`
	RowLabel   string `json:"rowLabel,omitempty"`
}

// Region groups hotspots the way the hardware is built (pad rows, side column, top row, ...) so the
// editor can talk about "pad row 3" instead of 64 anonymous boxes. Optional: a controller without
// regions renders exactly as before.
type Region struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Note     string   `json:"note,omitempty"`
	Hotspots []string `json:"hotspots"`
}

// Controller is what /api/controllers returns: hotspot metadata plus where to fetch the drawing and
// which mapping file it edits.
type Controller struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Note      string    `json:"note,omitempty"`
	Mode      string    `json:"mode"`
	Mapping   string    `json:"mapping"`
	Reference string    `json:"reference,omitempty"`
	Viewbox   []float64 `json:"viewbox"`
	SVG       string    `json:"svg"`
	SVGURL    string    `json:"svg_url"`
	Regions   []Region  `json:"regions,omitempty"`
	Hotspots  []Hotspot `json:"hotspots"`

	svgData []byte // the embedded drawing, never serialised
}

func loadController(id string, hotspotJSON, svgData []byte) (*Controller, error) {
	var c Controller
	if err := json.Unmarshal(hotspotJSON, &c); err != nil {
		return nil, fmt.Errorf("controllers/%s.json: %w", id, err)
	}
	if c.ID != id {
		return nil, fmt.Errorf("controllers/%s.json: declares id %q", id, c.ID)
	}
	if c.Name == "" || len(c.Viewbox) != 4 {
		return nil, fmt.Errorf("controllers/%s.json: name and a 4-number viewbox are required", id)
	}
	if c.Mode == "" {
		c.Mode = modeGenerate
	}
	if c.Mode != modeGenerate && c.Mode != modeRegion {
		return nil, fmt.Errorf("controllers/%s.json: mode must be %q or %q, got %q", id, modeGenerate, modeRegion, c.Mode)
	}
	if c.Mapping == "" || filepath.Base(c.Mapping) != c.Mapping {
		return nil, fmt.Errorf("controllers/%s.json: mapping must be a plain file name", id)
	}
	c.SVG = filepath.Base(c.SVG)
	if c.SVG == "." || c.SVG == "" {
		return nil, fmt.Errorf("controllers/%s.json: svg is required", id)
	}
	c.SVGURL = "/" + c.SVG
	c.svgData = svgData
	if len(c.Hotspots) == 0 {
		return nil, fmt.Errorf("controllers/%s.json: no hotspots", id)
	}
	seen := map[string]bool{}
	for _, h := range c.Hotspots {
		switch {
		case h.ID == "":
			return nil, fmt.Errorf("controllers/%s.json: hotspot without id", id)
		case seen[h.ID]:
			return nil, fmt.Errorf("controllers/%s.json: duplicate hotspot id %q", id, h.ID)
		case h.Control == "":
			return nil, fmt.Errorf("controllers/%s.json: hotspot %q without control", id, h.ID)
		case h.Index < 1:
			return nil, fmt.Errorf("controllers/%s.json: hotspot %q has index %d, want >= 1", id, h.ID, h.Index)
		case h.W <= 0 || h.H <= 0:
			return nil, fmt.Errorf("controllers/%s.json: hotspot %q has no area", id, h.ID)
		}
		seen[h.ID] = true
	}
	return &c, nil
}

// controllerList is parsed once at startup. Every input is a compile-time constant covered by tests,
// so a parse error here is a build mistake, not a runtime condition.
var controllerList = []*Controller{
	mustController("c1f", c1fHotspotJSON, c1fSVG),
	mustController("xt", xtHotspotJSON, xtSVG),
	mustController("lp", lpHotspotJSON, lpSVG),
}

// c1f stays the default controller, so the existing endpoints and the C1F deploy path are unchanged.
var c1f = controllerList[0]

func mustController(id string, hotspotJSON, svgData []byte) *Controller {
	c, err := loadController(id, hotspotJSON, svgData)
	if err != nil {
		panic(err)
	}
	return c
}

// controllerByID resolves the ?controller= query parameter. An empty id means the C1F, which is what
// every endpoint did before the X-Touch One existed.
func controllerByID(id string) (*Controller, bool) {
	if id == "" {
		return c1f, true
	}
	for _, c := range controllerList {
		if c.ID == id {
			return c, true
		}
	}
	return nil, false
}

// mappingPath is where this controller's mapping lives. The C1F keeps the historical mapping.json.
func (c *Controller) mappingPath(cfg Config) string {
	if c.Mapping == "mapping.json" {
		return cfg.MappingPath()
	}
	return filepath.Join(cfg.ConfigDir, c.Mapping)
}

func (c *Controller) backupPath(cfg Config) string { return c.mappingPath(cfg) + ".bak" }

// hotspotFor finds the hotspot that addresses one slot of a control.
func (c *Controller) hotspotFor(control string, index int) (Hotspot, bool) {
	for _, h := range c.Hotspots {
		if h.Control == control && h.Index == index {
			return h, true
		}
	}
	return Hotspot{}, false
}

// coveredControl reports whether every slot the mapping declares for this control has a hotspot.
// A grouped control with 10 numbers needs 10 hotspots, not one.
func (c *Controller) coveredControl(control string, slots int) bool {
	for i := 1; i <= slots; i++ {
		if _, ok := c.hotspotFor(control, i); !ok {
			return false
		}
	}
	return slots > 0
}
