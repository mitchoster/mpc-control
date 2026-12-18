package main

// MPC Control — a browser console for MPC controller scripts, running on the MPC itself.
//
// One static armv7 binary, no interpreter, no node, no curl: the device has busybox, wget and a
// read-only-ish rootfs. See AGENTS.md for build, deploy and the constraints this lives under.

import (
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const version = "1.3.0"

//go:embed web/index.html
var webFS embed.FS

//go:embed testdata/console1fader-mk1.json
var exampleMapping []byte

//go:embed controls/xtouchone.json
var xtExampleMapping []byte

//go:embed controls/launchpadpro.json
var lpExampleMapping []byte

// exampleMappings is the "Load the reference mapping" content per controller.
var exampleMappings = map[string][]byte{"c1f": exampleMapping, "xt": xtExampleMapping, "lp": lpExampleMapping}

func main() {
	var (
		addr      = flag.String("addr", "0.0.0.0:8099", "listen address")
		configDir = flag.String("config", "/data/mpc-control", "config folder (mapping.json, salt.private, passwd)")
		deviceDir = flag.String("device-dir", "/media/az01-internal-sd/MPC Documents/Devices", "MPC script folder on the device")
		passwd    = flag.String("passwd", "", "password file (default <config>/passwd); absent or empty = no auth")
		seqFile   = flag.String("seq-clients", "/proc/asound/seq/clients", "ALSA sequencer client list")
		restart   = flag.String("restart", "systemctl restart acvs", "restart command run after a verified deploy (empty = never restart)")
		s49Binary = flag.String("s49-binary", defaultS49Binary, "path to the s49bridge binary, for Suite status")
		s49Launcher = flag.String("s49-launcher-dir", "", "S49 Mode-menu launcher folder (default: <device-dir's parent>/Launchers/S49 Bridge)")
		procRootFlag = flag.String("proc-root", defaultProcRoot, "proc filesystem root, used to find the running s49bridge process")
		systemctl   = flag.String("systemctl", defaultSystemctlCmd, "systemctl command used by Suite status and the S49 service controls")
		showVer   = flag.Bool("version", false, "print version and exit")
	)
	flag.Parse()
	if *showVer {
		fmt.Println("mpc-control " + version)
		return
	}

	cfg := Config{ConfigDir: *configDir, DeviceDir: *deviceDir, PasswdPath: *passwd}
	if cfg.PasswdPath == "" {
		cfg.PasswdPath = cfg.ConfigDir + "/passwd"
	}
	cfg.RestartCmd = strings.Fields(*restart)
	cfg.S49Binary = *s49Binary
	cfg.S49LauncherDir = *s49Launcher
	cfg.ProcRoot = *procRootFlag
	cfg.SystemctlCmd = *systemctl
	if err := os.MkdirAll(cfg.ConfigDir, 0o755); err != nil {
		log.Printf("warning: cannot create %s: %v", cfg.ConfigDir, err)
	}

	app := &server{cfg: cfg, seqFile: *seqFile}
	srv := &http.Server{
		Addr:              *addr,
		Handler:           app.handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      120 * time.Second,
	}
	log.Printf("mpc-control %s on %s  config=%s  device=%s  auth=%v  restart=%v",
		version, *addr, cfg.ConfigDir, cfg.DeviceDir, app.authEnabled(), cfg.RestartCmd)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

type server struct {
	cfg     Config
	seqFile string

	// learnMu guards learning: two learn runs would fight over the same device script.
	learnMu  sync.Mutex
	learning bool
}

// handler wires the routes; main() and the HTTP tests share it so nothing is tested twice.
func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.index)
	mux.HandleFunc("/api/ports", s.ports)
	mux.HandleFunc("/api/mapping", s.mapping)
	mux.HandleFunc("/api/mapping/validate", s.validateMapping)
	mux.HandleFunc("/api/mapping/example", s.example)
	mux.HandleFunc("/api/deploy", s.deploy)
	mux.HandleFunc("/api/status", s.status)
	mux.HandleFunc("/api/actions", s.actions)
	mux.HandleFunc("/api/config", s.config)
	mux.HandleFunc("/api/controller", s.controller)
	mux.HandleFunc("/api/controllers", s.controllers)
	mux.HandleFunc("/api/suite/status", s.suiteStatus)
	mux.HandleFunc("/api/suite/profiles", s.suiteProfiles)
	mux.HandleFunc("/api/suite/s49/service", s.suiteS49Service)
	// one route for every controller drawing: /c1f.svg, /xt.svg, /lp.svg, ...
	for _, c := range controllerList {
		mux.HandleFunc(c.SVGURL, s.controllerSVG)
	}
	mux.HandleFunc("/api/learn", s.learn)
	return s.auth(s.logRequests(mux))
}

// ---- middleware -----------------------------------------------------------------------------

type statusRecorder struct {
	http.ResponseWriter
	code int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.code = code
	r.ResponseWriter.WriteHeader(code)
}

func (s *server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, code: 200}
		next.ServeHTTP(rec, r)
		log.Printf("%s %s %d %s", r.Method, r.URL.Path, rec.code, time.Since(start).Round(time.Millisecond))
	})
}

// authEnabled: a password file that exists and holds at least one usable line turns auth on.
// The file is re-read per request, so adding or removing it needs no restart.
func (s *server) credentials() map[string]string {
	data, err := os.ReadFile(s.cfg.PasswdPath)
	if err != nil {
		return nil
	}
	users := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		user, secret, ok := strings.Cut(line, ":")
		if !ok || user == "" || secret == "" {
			continue
		}
		users[user] = secret
	}
	return users
}

func (s *server) authEnabled() bool { return len(s.credentials()) > 0 }

func (s *server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		users := s.credentials()
		if len(users) == 0 {
			next.ServeHTTP(w, r)
			return
		}
		user, password, ok := r.BasicAuth()
		expected, known := users[user]
		if !ok || !known || !secretEqual(expected, password) {
			w.Header().Set("WWW-Authenticate", `Basic realm="MPC Control"`)
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// secretEqual compares a stored secret with a supplied password. A stored secret of the form
// "sha256:<hex>" is compared against sha256(password); anything else is compared as plain text,
// which is only acceptable because this listener is meant for a trusted LAN.
func secretEqual(expected, supplied string) bool {
	if hash, ok := strings.CutPrefix(expected, "sha256:"); ok {
		sum := sha256.Sum256([]byte(supplied))
		return subtle.ConstantTimeCompare([]byte(hash), []byte(fmt.Sprintf("%x", sum))) == 1
	}
	return subtle.ConstantTimeCompare([]byte(expected), []byte(supplied)) == 1
}

// ---- handlers -------------------------------------------------------------------------------

func (s *server) index(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "GET only")
		return
	}
	page, err := webFS.ReadFile("web/index.html")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(page)
}

func (s *server) ports(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "GET only")
		return
	}
	writeJSON(w, http.StatusOK, ReadPorts(s.seqFile))
}

// mapping: GET returns the controller's mapping verbatim, PUT replaces it (validate first, keep .bak).
func (s *server) mapping(w http.ResponseWriter, r *http.Request) {
	ctrl, err := controllerFromRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	switch r.Method {
	case http.MethodGet:
		data, err := LoadMappingFor(s.cfg, ctrl)
		if err != nil {
			writeError(w, http.StatusNotFound, "no "+ctrl.Mapping+" yet: "+err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(data)
	case http.MethodPut:
		body, err := readBody(r)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := SaveMappingFor(s.cfg, ctrl, body); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		mapping, _ := DecodeJSON(body)
		name := ""
		if v, ok := mapping.Get("name"); ok && v.IsString() {
			name = v.Str
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "name": name, "controller": ctrl.ID,
			"path": ctrl.mappingPath(s.cfg), "backup": ctrl.backupPath(s.cfg),
		})
	default:
		writeError(w, http.StatusMethodNotAllowed, "GET or PUT only")
	}
}

func (s *server) validateMapping(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "POST only")
		return
	}
	body, err := readBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	mapping, err := DecodeJSON(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if err := Validate(mapping, "mapping.json"); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	spec := Normalise(mapping)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"name":     field(spec, "name").Str,
		"controls": len(field(spec, "controls").Arr),
	})
}

func (s *server) example(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "GET only")
		return
	}
	ctrl, err := controllerFromRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	data, ok := exampleMappings[ctrl.ID]
	if !ok {
		writeError(w, http.StatusNotFound, "no reference mapping for "+ctrl.ID)
		return
	}
	filename := ctrl.ID + ".json"
	if ctrl.Reference != "" {
		filename = filepath.Base(ctrl.Reference)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `inline; filename="`+filename+`"`)
	w.Write(data)
}

func (s *server) deploy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "POST only")
		return
	}
	ctrl, err := controllerFromRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(s.cfg.RestartCmd) == 0 {
		log.Printf("deploy: restart disabled by flag")
	}
	start := time.Now()
	var result DeployResult
	if ctrl.Mode == modeRegion {
		result = DeployButtonMap(s.cfg, ctrl)
	} else {
		result = Deploy(s.cfg, ctrl.mappingPath(s.cfg))
	}
	log.Printf("deploy %s: ok=%v restarted=%v in %s", ctrl.ID, result.OK, result.Restarted,
		time.Since(start).Round(time.Millisecond))
	code := http.StatusOK
	if !result.OK {
		code = http.StatusInternalServerError
	}
	writeJSON(w, code, result)
}

func (s *server) status(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "GET only")
		return
	}
	writeJSON(w, http.StatusOK, CollectStatus(s.cfg))
}

func (s *server) actions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "GET only")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"actions": actionList()})
}

func (s *server) config(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "GET only")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":     version,
		"config_dir":  s.cfg.ConfigDir,
		"device_dir":  s.cfg.DeviceDir,
		"mapping":     s.cfg.MappingPath(),
		"salt":        s.cfg.SaltPath(),
		"passwd_file": s.cfg.PasswdPath,
		"auth":        s.authEnabled(),
		"restart":     strings.Join(s.cfg.RestartCmd, " "),
		"seq_clients": s.seqFile,
		"hostname":    hostname(),
	})
}

// ---- suite ------------------------------------------------------------------------------------

func (s *server) suiteStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "GET only")
		return
	}
	writeJSON(w, http.StatusOK, CollectSuiteStatus(s.cfg, s.seqFile))
}

func (s *server) suiteProfiles(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "GET only")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profiles": roleProfiles})
}

// suiteS49Service starts/stops/restarts the installed s49bridge unit. See SuiteS49Service
// (suite.go) for the confirm-gated dry run; this handler only validates the request shape.
func (s *server) suiteS49Service(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "POST only")
		return
	}
	body, err := readBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var req SuiteServiceRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	result, err := SuiteS49Service(s.cfg, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	log.Printf("suite s49 service: action=%s confirm=%v ok=%v dry_run=%v", req.Action, req.Confirm, result.OK, result.DryRun)
	code := http.StatusOK
	if !result.OK {
		code = http.StatusInternalServerError
	}
	writeJSON(w, code, result)
}

// ---- controller + learn ---------------------------------------------------------------------

func (s *server) controller(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "GET only")
		return
	}
	ctrl, err := controllerFromRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ctrl)
}

// controllers is the list the Controller tab's selector is built from.
func (s *server) controllers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "GET only")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"controllers": controllerList})
}

func (s *server) controllerSVG(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "GET only")
		return
	}
	for _, c := range controllerList {
		if c.SVGURL == r.URL.Path {
			w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.Write(c.svgData)
			return
		}
	}
	writeError(w, http.StatusNotFound, "not found")
}

// controllerFromRequest reads ?controller=; an empty value means the C1F, so every endpoint that
// predates the X-Touch One keeps its behaviour.
func controllerFromRequest(r *http.Request) (*Controller, error) {
	id := r.URL.Query().Get("controller")
	ctrl, ok := controllerByID(id)
	if !ok {
		ids := make([]string, 0, len(controllerList))
		for _, c := range controllerList {
			ids = append(ids, c.ID)
		}
		return nil, fmt.Errorf("unknown controller %q (have %s)", id, strings.Join(ids, ", "))
	}
	return ctrl, nil
}

// learn swaps in a probe script, waits for one MIDI gesture and puts the mapping back.
func (s *server) learn(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "POST only")
		return
	}
	body, err := readBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var req LearnRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	ctrl, ok := controllerByID(req.Controller)
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown controller "+req.Controller)
		return
	}
	if ctrl.Mode == modeRegion {
		// The probe replaces the running script wholesale, and the X-Touch script's display, jog and
		// motor code cannot be regenerated. Refusing here is the only safe answer.
		msg := "learn is disabled for " + ctrl.Name + ": it swaps the whole script for a probe and the " +
			"hand-written display, jog and motor code cannot be regenerated"
		writeJSON(w, http.StatusConflict, LearnResult{OK: false, Error: msg,
			Steps: []Step{{Step: "check controller", Detail: msg}}})
		return
	}
	if req.Control == "" {
		writeError(w, http.StatusBadRequest, "control is required")
		return
	}
	if req.Index == 0 {
		req.Index = 1
	}
	if req.Index < 1 {
		writeError(w, http.StatusBadRequest, "index must be >= 1")
		return
	}

	mappingBytes, err := LoadMappingFor(s.cfg, ctrl)
	if err != nil {
		writeError(w, http.StatusNotFound, "no mapping.json yet — save one before learning: "+err.Error())
		return
	}
	// Refuse before touching the device: an unsigned probe cannot be restored.
	salt, err := readSalt(s.cfg.SaltPath())
	if err != nil {
		writeJSON(w, http.StatusConflict, LearnResult{
			OK: false, Error: err.Error(),
			Steps: []Step{{Step: "read salt", Detail: err.Error()}},
		})
		return
	}

	if !s.beginLearn() {
		writeError(w, http.StatusConflict, "a learn is already running — wait for it to finish")
		return
	}
	defer s.endLearn()

	timeout := time.Duration(req.TimeoutSeconds) * time.Second
	start := time.Now()
	result := Learn(realLearnDevice{cfg: s.cfg}, mappingBytes, salt, req, learnOptions{Timeout: timeout})
	log.Printf("learn: ok=%v control=%s[%d] cc=%d in %s", result.OK, req.Control, req.Index, result.CC, time.Since(start).Round(time.Millisecond))
	code := http.StatusOK
	if !result.OK {
		code = http.StatusInternalServerError
	}
	writeJSON(w, code, result)
}

func (s *server) beginLearn() bool {
	s.learnMu.Lock()
	defer s.learnMu.Unlock()
	if s.learning {
		return false
	}
	s.learning = true
	return true
}

func (s *server) endLearn() {
	s.learnMu.Lock()
	s.learning = false
	s.learnMu.Unlock()
}

// ---- helpers --------------------------------------------------------------------------------

func readBody(r *http.Request) ([]byte, error) {
	if !strings.Contains(r.Header.Get("Content-Type"), "json") &&
		!strings.Contains(r.Header.Get("Content-Type"), "text/plain") &&
		r.Header.Get("Content-Type") != "" {
		return nil, errors.New("send the mapping as application/json")
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if len(body) == 0 {
		return nil, errors.New("empty body")
	}
	return body, nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"ok": false, "error": msg})
}

func hostname() string {
	name, err := os.Hostname()
	if err != nil {
		return "unknown"
	}
	return name
}
