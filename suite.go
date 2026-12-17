package main

// The Suite page: per-device status for the controller suite in
// AKAI_MPC/Lab/controllers-suite/PLAN.md (S49 MK2, Console 1 Fader, Launchpad Pro) plus start/stop/
// restart for the S49 bridge's installed systemd service. Everything here is read-only except
// SuiteS49Service, which never runs a command unless the request says Confirm: true — the same
// explicit go-ahead Deploy's button already asks for in the browser.
//
// ControlApp does not install the S49 bridge (binary, launcher folder, systemd unit): that is
// Lab/s49-mk2/launcher/install-device.sh, run once by the owner. This only reports what is already
// there and can start/stop/restart the unit it installed.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	defaultProcRoot     = "/proc"
	defaultSystemctlCmd = "systemctl"
	defaultS49Binary    = "/data/s49mk2/s49bridge"
	s49ServiceName      = "s49bridge"
	s49ProcessName      = "s49bridge"
)

func (c Config) procRoot() string {
	if c.ProcRoot != "" {
		return c.ProcRoot
	}
	return defaultProcRoot
}

func (c Config) systemctlCmd() string {
	if c.SystemctlCmd != "" {
		return c.SystemctlCmd
	}
	return defaultSystemctlCmd
}

func (c Config) s49Binary() string {
	if c.S49Binary != "" {
		return c.S49Binary
	}
	return defaultS49Binary
}

// s49LauncherDir is where the Mode-menu launcher folder lives: DeviceDir is
// ".../MPC Documents/Devices", launchers are its sibling "Launchers/<name>".
func (c Config) s49LauncherDir() string {
	if c.S49LauncherDir != "" {
		return c.S49LauncherDir
	}
	return filepath.Join(filepath.Dir(c.DeviceDir), "Launchers", "S49 Bridge")
}

// ---- role profiles ----------------------------------------------------------------------------

// RoleProfile is one baked, static entry of the suite's target roles (PLAN.md "Target roles"):
// every device keeps one fixed role, all four live together, there is no runtime mode switch.
type RoleProfile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
	Note string `json:"note,omitempty"`
}

var roleProfiles = []RoleProfile{
	{ID: "s49", Name: "S49 MK2", Role: "Play surface for the selected track: keys, 8 encoders, displays, presets, transport"},
	{ID: "c1f", Name: "Console 1 Fader", Role: "Mixer: faders, sends, pan, mute/solo",
		Note: "when present, S49 knobs default to Q-Link instead of track volume"},
	{ID: "lp", Name: "Launchpad Pro", Role: "Clips/scenes"},
	{ID: "controlapp", Name: "ControlApp", Role: "Config, deploy, status"},
}

// ---- shared probes ------------------------------------------------------------------------------

// ALSAMatch is whether an ALSA sequencer client/port whose name contains a substring was found.
type ALSAMatch struct {
	Present bool   `json:"present"`
	Client  string `json:"client,omitempty"`
	Port    string `json:"port,omitempty"`
}

// findALSA searches /proc/asound/seq/clients (already parsed into a PortsReport) for a client or
// port name containing substr, case-insensitively. Controller surfaces enumerate as a client with
// one port (e.g. "S49MK2" / "Surface") or as a single combined name (e.g. "Console 1 Fader MIDI 1"),
// so both the client and its ports are checked.
func findALSA(report PortsReport, substr string) ALSAMatch {
	low := strings.ToLower(substr)
	for _, c := range report.Clients {
		if strings.Contains(strings.ToLower(c.Name), low) {
			return ALSAMatch{Present: true, Client: c.Name}
		}
		for _, p := range c.Ports {
			if strings.Contains(strings.ToLower(p.Name), low) {
				return ALSAMatch{Present: true, Client: c.Name, Port: p.Name}
			}
		}
	}
	return ALSAMatch{}
}

// deviceScriptFiles lists the .lua/.ini basenames in the device script folder whose name contains
// filter (case-insensitive); filter == "" lists every script. A missing folder is not an error here
// — CollectSuiteStatus reports that separately — it just means no scripts.
func deviceScriptFiles(deviceDir, filter string) []string {
	entries, err := os.ReadDir(deviceDir)
	if err != nil {
		return nil
	}
	low := strings.ToLower(filter)
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		switch strings.ToLower(filepath.Ext(name)) {
		case ".lua", ".ini":
		default:
			continue
		}
		if filter == "" || strings.Contains(strings.ToLower(name), low) {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// processRunning looks for a running process named exactly name under procRoot (normally /proc),
// by reading /proc/<pid>/comm. This avoids depending on a `pidof` binary, which the device's
// busybox may or may not carry, and is one directory walk the tests can point at a fake tree.
func processRunning(procRoot, name string) (bool, int) {
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return false, 0
	}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		comm, err := os.ReadFile(filepath.Join(procRoot, e.Name(), "comm"))
		if err != nil {
			continue
		}
		if strings.TrimSpace(string(comm)) == name {
			return true, pid
		}
	}
	return false, 0
}

// isEnabledState is systemctl is-enabled's vocabulary — unlike is-active it is not binary, and a
// non-zero exit for e.g. "disabled" is expected, not a failure.
func isEnabledState(out string) bool {
	switch out {
	case "enabled", "enabled-runtime", "disabled", "disabled-runtime", "static", "masked",
		"masked-runtime", "alias", "generated", "indirect", "transient", "not-found", "bad":
		return true
	}
	return false
}

// ---- per-device status --------------------------------------------------------------------------

// S49Status covers the native bridge (usbfs HID + ALSA userspace port), its Mode-menu launcher
// folder and its installed systemd unit — three independent things that can each be missing.
type S49Status struct {
	ALSA                ALSAMatch `json:"alsa"`
	DeviceScripts       []string  `json:"device_scripts"`
	BridgeRunning       bool      `json:"bridge_running"`
	BridgePID           int       `json:"bridge_pid,omitempty"`
	BridgeBinary        string    `json:"bridge_binary"`
	BridgeBinaryPresent bool      `json:"bridge_binary_present"`
	Service             string    `json:"service"`
	ServiceActive       string    `json:"service_active"`
	ServiceActiveError  string    `json:"service_active_error,omitempty"`
	ServiceEnabled      string    `json:"service_enabled"`
	ServiceEnabledError string    `json:"service_enabled_error,omitempty"`
	LauncherDir         string    `json:"launcher_dir"`
	LauncherPresent     bool      `json:"launcher_present"`
	Note                string    `json:"note,omitempty"`
}

func collectS49Status(cfg Config, ports PortsReport) S49Status {
	s := S49Status{
		DeviceScripts: deviceScriptFiles(cfg.DeviceDir, "s49"),
		BridgeBinary:  cfg.s49Binary(),
		Service:       s49ServiceName,
		LauncherDir:   cfg.s49LauncherDir(),
	}
	s.ALSA = findALSA(ports, "S49MK2")
	s.BridgeRunning, s.BridgePID = processRunning(cfg.procRoot(), s49ProcessName)
	if info, err := os.Stat(s.BridgeBinary); err == nil && !info.IsDir() {
		s.BridgeBinaryPresent = true
	}
	if info, err := os.Stat(s.LauncherDir); err == nil && info.IsDir() {
		s.LauncherPresent = true
	}

	if out, err := runCmd(3*time.Second, cfg.systemctlCmd(), "is-active", s49ServiceName); err != nil && out == "" {
		s.ServiceActive = "unavailable"
		s.ServiceActiveError = err.Error()
	} else if !isUnitState(out) {
		s.ServiceActive = "unavailable"
		s.ServiceActiveError = firstLine(out)
	} else {
		s.ServiceActive = out
	}

	if out, err := runCmd(3*time.Second, cfg.systemctlCmd(), "is-enabled", s49ServiceName); err != nil && out == "" {
		s.ServiceEnabled = "unavailable"
		s.ServiceEnabledError = err.Error()
	} else if !isEnabledState(out) {
		s.ServiceEnabled = "unavailable"
		s.ServiceEnabledError = firstLine(out)
	} else {
		s.ServiceEnabled = out
	}

	if !s.ALSA.Present && !s.BridgeRunning {
		s.Note = "bridge not running and no S49MK2 ALSA port — device unplugged, or the bridge is not started"
	}
	return s
}

// ConsoleFaderStatus reuses deployedState (status.go), which already compares the generated script
// against mapping.json — the C1F's own mapping file (controller.go keeps mapping.json as its path).
type ConsoleFaderStatus struct {
	ALSA          ALSAMatch     `json:"alsa"`
	DeviceScripts []string      `json:"device_scripts"`
	Deployed      DeployedState `json:"deployed"`
}

func collectConsoleFaderStatus(cfg Config, ports PortsReport) ConsoleFaderStatus {
	return ConsoleFaderStatus{
		ALSA:          findALSA(ports, "Console 1 Fader"),
		DeviceScripts: deviceScriptFiles(cfg.DeviceDir, "console1fader"),
		Deployed:      deployedState(cfg),
	}
}

// LaunchpadStatus: the ControlApp "lp" controller (controller.go) and the hand-written clip
// launcher in Lab/launchpad-clips/LaunchpadClips.lua both target this port but are different
// scripts; this only reports what is on disk, it does not guess which one currently owns the port.
type LaunchpadStatus struct {
	ALSA          ALSAMatch `json:"alsa"`
	DeviceScripts []string  `json:"device_scripts"`
	Note          string    `json:"note,omitempty"`
}

func collectLaunchpadStatus(cfg Config, ports PortsReport) LaunchpadStatus {
	s := LaunchpadStatus{
		ALSA:          findALSA(ports, "Launchpad Pro"),
		DeviceScripts: deviceScriptFiles(cfg.DeviceDir, "launchpad"),
	}
	if len(s.DeviceScripts) == 0 {
		s.Note = "no Launchpad script in the device folder — LaunchpadClips.lua is deployed from " +
			"Lab/launchpad-clips, not from this app"
	}
	return s
}

// SuiteStatus is the whole Suite page in one call.
type SuiteStatus struct {
	Time     string             `json:"time"`
	S49      S49Status          `json:"s49"`
	C1F      ConsoleFaderStatus `json:"c1f"`
	LP       LaunchpadStatus    `json:"lp"`
	Profiles []RoleProfile      `json:"profiles"`
}

func CollectSuiteStatus(cfg Config, seqFile string) SuiteStatus {
	ports := ReadPorts(seqFile)
	return SuiteStatus{
		Time:     time.Now().Format("2006-01-02 15:04:05"),
		S49:      collectS49Status(cfg, ports),
		C1F:      collectConsoleFaderStatus(cfg, ports),
		LP:       collectLaunchpadStatus(cfg, ports),
		Profiles: roleProfiles,
	}
}

// ---- S49 service control --------------------------------------------------------------------

// SuiteServiceRequest is POST /api/suite/s49/service's body. Confirm defaults to false (JSON
// omission decodes to the zero value), so a bare {"action":"restart"} is a dry run by construction.
type SuiteServiceRequest struct {
	Action  string `json:"action"`
	Confirm bool   `json:"confirm"`
}

type SuiteServiceResult struct {
	OK      bool   `json:"ok"`
	Service string `json:"service"`
	Action  string `json:"action"`
	DryRun  bool   `json:"dry_run"`
	Command string `json:"command"`
	Steps   []Step `json:"steps"`
}

var suiteServiceActions = map[string]bool{"start": true, "stop": true, "restart": true}

// SuiteS49Service starts, stops or restarts the s49bridge systemd unit that
// Lab/s49-mk2/launcher/install-device.sh installs. With Confirm false (the default) it reports the
// exact command it would run and changes nothing — refuses before touching anything, the same way
// Deploy refuses before writing when the salt is missing. The caller (the Suite page's buttons)
// supplies Confirm only after its own confirm() dialog, mirroring the Deploy button.
func SuiteS49Service(cfg Config, req SuiteServiceRequest) (SuiteServiceResult, error) {
	res := SuiteServiceResult{Service: s49ServiceName, Action: req.Action, Steps: []Step{}}
	if !suiteServiceActions[req.Action] {
		return res, fmt.Errorf("unknown action %q (have start, stop, restart)", req.Action)
	}
	res.Command = fmt.Sprintf("%s %s %s", cfg.systemctlCmd(), req.Action, s49ServiceName)

	if !req.Confirm {
		res.DryRun = true
		res.OK = true
		res.Steps = append(res.Steps, Step{Step: "dry run", OK: true,
			Detail: "would run: " + res.Command + " — pass confirm:true to execute"})
		return res, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, cfg.systemctlCmd(), req.Action, s49ServiceName)
	out, err := cmd.CombinedOutput()
	if err != nil {
		res.Steps = append(res.Steps, Step{Step: req.Action, OK: false,
			Detail: fmt.Sprintf("%v: %s", err, strings.TrimSpace(string(out)))})
		return res, nil
	}
	res.OK = true
	res.Steps = append(res.Steps, Step{Step: req.Action, OK: true, Detail: res.Command})
	return res, nil
}
