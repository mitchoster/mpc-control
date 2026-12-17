package main

// Device facts for the Status and Ports pages. Everything here is read-only.

import (
	"context"
	"crypto/sha256"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ---- ALSA sequencer ports -------------------------------------------------------------------

type Port struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Flags string `json:"flags"`
	In    bool   `json:"in"`
	Out   bool   `json:"out"`
	Tag   string `json:"tag"`
}

type Client struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	In    int    `json:"in"`
	Out   int    `json:"out"`
	Ports []Port `json:"ports"`
}

type PortsReport struct {
	Source  string   `json:"source"`
	Clients []Client `json:"clients"`
	In      int      `json:"in"`
	Out     int      `json:"out"`
	Error   string   `json:"error,omitempty"`
}

var (
	clientLine = regexp.MustCompile(`^Client\s+(\d+)\s*:\s*"([^"]*)"(?:\s*\[([^\]]*)\])?`)
	portLine   = regexp.MustCompile(`^\s+Port\s+(\d+)\s*:\s*"([^"]*)"\s*\(([RrWwEeXx-]{4})\)\s*(?:\[([^\]]*)\])?`)
)

// ParsePorts reads /proc/asound/seq/clients. Direction comes from the four permission letters
// (r = can read/capture, w = can write/playback) and falls back to the [In]/[Out] tag. Note that
// install.py's --list-ports regex looks for the words (capture|duplex|playback) and therefore never
// matches a real kernel file; this parser follows the actual format.
func ParsePorts(text string) PortsReport {
	report := PortsReport{Clients: []Client{}, Source: "proc/asound/seq/clients"}
	var current *Client
	for _, line := range strings.Split(text, "\n") {
		if m := clientLine.FindStringSubmatch(line); m != nil {
			id, _ := strconv.Atoi(m[1])
			report.Clients = append(report.Clients, Client{ID: id, Name: m[2], Kind: m[3], Ports: []Port{}})
			current = &report.Clients[len(report.Clients)-1]
			continue
		}
		m := portLine.FindStringSubmatch(line)
		if m == nil || current == nil {
			continue
		}
		id, _ := strconv.Atoi(m[1])
		flags, tag := m[3], m[4]
		lower := strings.ToLower(flags)
		in := strings.Contains(lower, "r")
		out := strings.Contains(lower, "w")
		if !in && !out {
			in = strings.Contains(tag, "In")
			out = strings.Contains(tag, "Out")
		}
		port := Port{ID: id, Name: m[2], Flags: flags, In: in, Out: out, Tag: tag}
		current.Ports = append(current.Ports, port)
		if in {
			current.In++
			report.In++
		}
		if out {
			current.Out++
			report.Out++
		}
	}
	return report
}

func ReadPorts(path string) PortsReport {
	data, err := os.ReadFile(path)
	if err != nil {
		r := PortsReport{Clients: []Client{}, Source: path}
		r.Error = "cannot read " + path + ": " + err.Error()
		return r
	}
	report := ParsePorts(string(data))
	report.Source = path
	return report
}

// ---- Status ---------------------------------------------------------------------------------

type FileState struct {
	Path  string `json:"path"`
	Found bool   `json:"found"`
	Bytes int64  `json:"bytes,omitempty"`
	MTime string `json:"mtime,omitempty"`
	Note  string `json:"note,omitempty"`
}

type DeployedState struct {
	Name     string `json:"name,omitempty"`
	Lua      string `json:"lua,omitempty"`
	Ini      string `json:"ini,omitempty"`
	Present  bool   `json:"present"`
	UpToDate bool   `json:"up_to_date"`
	Detail   string `json:"detail"`
}

type DiskState struct {
	Path    string `json:"path"`
	Total   uint64 `json:"total_bytes"`
	Free    uint64 `json:"free_bytes"`
	Percent int    `json:"used_percent"`
	Error   string `json:"error,omitempty"`
}

type FilmstripState struct {
	Path  string `json:"path"`
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
	Error string `json:"error,omitempty"`
}

type Status struct {
	Time       string         `json:"time"`
	Host       string         `json:"host"`
	Uptime     string         `json:"uptime,omitempty"`
	ACVS       string         `json:"acvs"`
	ACVSError  string         `json:"acvs_error,omitempty"`
	Journal    []string       `json:"journal"`
	JournalErr string         `json:"journal_error,omitempty"`
	Disk       DiskState      `json:"disk"`
	Filmstrips FilmstripState `json:"filmstrips"`
	Salt       FileState      `json:"salt"`
	Mapping    FileState      `json:"mapping"`
	DeviceDir  string         `json:"device_dir"`
	DeviceOK   bool           `json:"device_dir_ok"`
	Deployed   DeployedState  `json:"deployed"`
}

func runCmd(timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func isUnitState(out string) bool {
	switch out {
	case "active", "inactive", "failed", "activating", "deactivating", "reloading", "unknown", "maintenance":
		return true
	}
	return false
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func fileState(path string) FileState {
	state := FileState{Path: path}
	info, err := os.Stat(path)
	if err != nil {
		state.Note = "missing"
		return state
	}
	state.Found = true
	state.Bytes = info.Size()
	state.MTime = info.ModTime().Format("2006-01-02 15:04:05")
	return state
}

func journalLines(unit string, limit int) ([]string, string) {
	out, err := runCmd(5*time.Second, "journalctl", "-u", unit, "-n", "400", "--no-pager", "-o", "cat")
	if err != nil && out == "" {
		return []string{}, "journalctl: " + err.Error()
	}
	lines := []string{}
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "MPCTDBG") || strings.Contains(line, "lua call failed") {
			lines = append(lines, line)
		}
	}
	if len(lines) > limit {
		lines = lines[len(lines)-limit:]
	}
	return lines, ""
}

func diskState(path string) DiskState {
	state := DiskState{Path: path}
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		state.Error = err.Error()
		return state
	}
	state.Total = st.Blocks * uint64(st.Bsize)
	state.Free = st.Bavail * uint64(st.Bsize)
	if state.Total > 0 {
		state.Percent = int(100 - state.Free*100/state.Total)
	}
	return state
}

func filmstripState(path string) FilmstripState {
	state := FilmstripState{Path: path}
	err := filepath.WalkDir(path, func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return nil
		}
		state.Files++
		state.Bytes += info.Size()
		return nil
	})
	if err != nil {
		state.Error = err.Error()
	}
	return state
}

func deployedState(cfg Config) DeployedState {
	state := DeployedState{}
	mappingBytes, err := os.ReadFile(cfg.MappingPath())
	if err != nil {
		state.Detail = "no mapping.json yet"
		return state
	}
	salt, saltErr := readSalt(cfg.SaltPath())
	if saltErr != nil {
		salt = nil
	}
	built, err := Build(mappingBytes, filepath.Base(cfg.MappingPath()), salt)
	if err != nil {
		state.Detail = "mapping is not deployable: " + err.Error()
		return state
	}
	state.Name = built.Name
	state.Lua = filepath.Join(cfg.DeviceDir, built.Name+".lua")
	state.Ini = filepath.Join(cfg.DeviceDir, built.Name+".ini")

	deviceLua, err := os.ReadFile(state.Lua)
	if err != nil {
		state.Detail = "not deployed: " + state.Lua + " is missing"
		return state
	}
	state.Present = true
	deviceIni, err := os.ReadFile(state.Ini)
	if err != nil {
		state.Detail = "lua is there but the .ini is missing"
		return state
	}
	deviceSum := sha256.Sum256(deviceLua)
	newSum := sha256.Sum256(built.Lua)
	if deviceSum != newSum {
		state.Detail = "stale: the device .lua differs from what this mapping generates now — deploy again"
		return state
	}
	if salt == nil {
		state.Detail = "lua matches, checksum not verifiable (salt unreadable)"
		return state
	}
	state.UpToDate = checksumFromIni(string(deviceIni)) == built.Checksum
	if state.UpToDate {
		state.Detail = "up to date, checksum matches"
	} else {
		state.Detail = "lua matches but the .ini checksum does not — deploy again"
	}
	return state
}

func CollectStatus(cfg Config) Status {
	now, host := time.Now(), "unknown"
	if h, err := os.Hostname(); err == nil {
		host = h
	}
	status := Status{
		Time:       now.Format("2006-01-02 15:04:05"),
		Host:       host,
		ACVS:       "unknown",
		Journal:    []string{},
		Disk:       diskState("/data"),
		Filmstrips: filmstripState("/var/tmp/filmstrips"),
		Salt:       fileState(cfg.SaltPath()),
		Mapping:    fileState(cfg.MappingPath()),
		DeviceDir:  cfg.DeviceDir,
	}
	if out, err := runCmd(3*time.Second, "systemctl", "is-active", "acvs"); err != nil && out == "" {
		status.ACVS = "unavailable"
		status.ACVSError = err.Error()
	} else if !isUnitState(out) {
		status.ACVS = "unavailable"
		status.ACVSError = firstLine(out)
	} else {
		status.ACVS = out
	}
	status.Journal, status.JournalErr = journalLines("acvs", 20)
	if info, err := os.Stat(cfg.DeviceDir); err == nil && info.IsDir() {
		status.DeviceOK = true
	}
	status.Deployed = deployedState(cfg)
	if status.Mapping.Found {
		if data, err := os.ReadFile(cfg.MappingPath()); err == nil {
			if m, err := DecodeJSON(data); err == nil {
				status.Mapping.Note = "valid JSON"
				if name, ok := m.Get("name"); ok && name.IsString() {
					status.Mapping.Note = "mapping " + name.Str
				}
				if err := Validate(m, filepath.Base(cfg.MappingPath())); err != nil {
					status.Mapping.Note = "invalid: " + err.Error()
				}
			} else {
				status.Mapping.Note = "invalid JSON: " + err.Error()
			}
		}
	}
	if status.Salt.Found && status.Salt.Bytes != 36 {
		status.Salt.Note = "wrong size — must be 36 bytes"
	}
	return status
}

// ---- mapping file handling ------------------------------------------------------------------

// SaveMapping validates before writing and keeps the previous file as mapping.json.bak.
func SaveMapping(cfg Config, data []byte) error {
	return saveMapping(cfg.MappingPath(), cfg.BackupPath(), data)
}

// SaveMappingFor is SaveMapping for the controller the request addressed.
func SaveMappingFor(cfg Config, ctrl *Controller, data []byte) error {
	return saveMapping(ctrl.mappingPath(cfg), ctrl.backupPath(cfg), data)
}

func saveMapping(path, backup string, data []byte) error {
	mapping, err := DecodeJSON(data)
	if err != nil {
		return errors.New("invalid JSON: " + err.Error())
	}
	if err := Validate(mapping, "mapping.json"); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if existing, err := os.ReadFile(path); err == nil {
		if err := writeFileAtomic(backup, existing); err != nil {
			return err
		}
	}
	return writeFileAtomic(path, data)
}

func LoadMapping(cfg Config) ([]byte, error) {
	data, err := os.ReadFile(cfg.MappingPath())
	if err != nil {
		return nil, err
	}
	return data, nil
}

// LoadMappingFor reads the mapping of the controller the request addressed.
func LoadMappingFor(cfg Config, ctrl *Controller) ([]byte, error) {
	return os.ReadFile(ctrl.mappingPath(cfg))
}
