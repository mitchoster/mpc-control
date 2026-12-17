package main

// Deploy = install.py's job, done from the browser: generate -> sign -> copy -> verify -> restart.
//
// Two steps in install.py fail silently on the device (a wrong checksum= makes MPC drop the script
// with no log line; an input= that is not the exact ALSA port name binds but delivers nothing), so
// every step here reports its own result instead of "done".

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type Config struct {
	ConfigDir  string
	DeviceDir  string
	PasswdPath string
	RestartCmd []string

	// Suite (S49/Console 1 Fader/Launchpad Pro status + the S49 service controls, suite.go). Zero
	// values fall back to the real device paths/commands; see the accessors in suite.go.
	ProcRoot       string
	SystemctlCmd   string
	S49Binary      string
	S49LauncherDir string
}

func (c Config) MappingPath() string { return filepath.Join(c.ConfigDir, "mapping.json") }
func (c Config) BackupPath() string  { return filepath.Join(c.ConfigDir, "mapping.json.bak") }
func (c Config) SaltPath() string    { return filepath.Join(c.ConfigDir, "salt.private") }

type Step struct {
	Step    string `json:"step"`
	OK      bool   `json:"ok"`
	Detail  string `json:"detail,omitempty"`
	Skipped bool   `json:"skipped,omitempty"`
}

type DeployResult struct {
	OK         bool   `json:"ok"`
	Controller string `json:"controller,omitempty"`
	Checksum   string `json:"checksum,omitempty"`
	Lua        string `json:"lua,omitempty"`
	Ini        string `json:"ini,omitempty"`
	Restarted  bool   `json:"restarted"`
	Steps      []Step `json:"steps"`
}

type deployer struct {
	cfg   Config
	steps []Step
}

func (d *deployer) add(name string, err error, detail string) bool {
	if err != nil {
		d.steps = append(d.steps, Step{Step: name, OK: false, Detail: err.Error()})
		return false
	}
	d.steps = append(d.steps, Step{Step: name, OK: true, Detail: detail})
	return true
}

func (d *deployer) skip(rest ...string) {
	for _, name := range rest {
		d.steps = append(d.steps, Step{Step: name, Skipped: true, Detail: "not attempted"})
	}
}

// Deploy never invents a salt and never writes a mapping that fails validation.
// Deploy generates the whole script for one controller. mappingPath names that controller's mapping
// file; empty means the default (mapping.json, the Console 1 Fader). Before this took a path, every
// generated controller silently deployed the C1F script.
func Deploy(cfg Config, mappingPath string) DeployResult {
	if mappingPath == "" {
		mappingPath = cfg.MappingPath()
	}
	d := &deployer{cfg: cfg}
	res := DeployResult{Steps: []Step{}}

	mappingBytes, err := os.ReadFile(mappingPath)
	if !d.add("read mapping", err, mappingPath) {
		return finish(d, res)
	}
	salt, err := readSalt(cfg.SaltPath())
	if !d.add("read salt", err, fmt.Sprintf("%s (36 bytes, not shown)", cfg.SaltPath())) {
		d.skip("validate mapping", "generate lua", "sign ini", "write lua", "write ini", "verify on device", "restart acvs")
		return finish(d, res)
	}
	built, err := Build(mappingBytes, filepath.Base(mappingPath), salt)
	if err != nil {
		// Build covers decode + validate + emit; surface which half failed by validating first.
		if m, derr := DecodeJSON(mappingBytes); derr == nil {
			if verr := Validate(m, filepath.Base(mappingPath)); verr != nil {
				d.add("validate mapping", verr, "")
				d.skip("generate lua", "sign ini", "write lua", "write ini", "verify on device", "restart acvs")
				return finish(d, res)
			}
		}
		d.add("generate lua", err, "")
		d.skip("write lua", "write ini", "verify on device", "restart acvs")
		return finish(d, res)
	}
	d.add("validate mapping", nil, fmt.Sprintf("%s: %d control groups", built.Name, len(field(built.Spec, "controls").Arr)))
	d.add("generate lua", nil, fmt.Sprintf("%d bytes, engine.lua appended verbatim", len(built.Lua)))
	d.add("sign ini", nil, "sha256(lua||salt) = "+built.Checksum)

	luaPath := filepath.Join(cfg.DeviceDir, built.Name+".lua")
	iniPath := filepath.Join(cfg.DeviceDir, built.Name+".ini")
	res.Lua, res.Ini, res.Checksum = luaPath, iniPath, built.Checksum

	if info, err := os.Stat(cfg.DeviceDir); err != nil || !info.IsDir() {
		err := fmt.Errorf("device folder %s is not there — is the SD card mounted?", cfg.DeviceDir)
		d.add("write lua", err, "")
		d.skip("write ini", "verify on device", "restart acvs")
		return finish(d, res)
	}

	// Keep the previous pair around: a bad mapping should be one `mv` away from undo.
	for _, p := range []string{luaPath, iniPath} {
		if data, err := os.ReadFile(p); err == nil {
			_ = writeFileAtomic(p+".bak", data)
		}
	}

	if !d.add("write lua", writeFileAtomic(luaPath, built.Lua), luaPath) {
		d.skip("write ini", "verify on device", "restart acvs")
		return finish(d, res)
	}
	if !d.add("write ini", writeFileAtomic(iniPath, []byte(built.Ini)), iniPath) {
		d.skip("verify on device", "restart acvs")
		return finish(d, res)
	}

	verifyErr, verifyDetail := verifyOnDisk(luaPath, iniPath, built, salt)
	if !d.add("verify on device", verifyErr, verifyDetail) {
		d.skip("restart acvs")
		return finish(d, res)
	}

	if len(cfg.RestartCmd) == 0 {
		d.steps = append(d.steps, Step{Step: "restart acvs", Skipped: true, Detail: "disabled by -restart ''"})
		return finish(d, res)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, cfg.RestartCmd[0], cfg.RestartCmd[1:]...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		d.add("restart acvs", fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out))), "")
		return finish(d, res)
	}
	d.add("restart acvs", nil, strings.Join(cfg.RestartCmd, " "))
	res.Restarted = true
	return finish(d, res)
}

func finish(d *deployer, res DeployResult) DeployResult {
	res.Steps = d.steps
	res.OK = true
	for _, s := range d.steps {
		if !s.OK && !s.Skipped {
			res.OK = false
		}
	}
	return res
}

// verifyOnDisk re-reads what landed and recomputes the checksum from the bytes on disk — the only
// check that catches a truncated write, a stale file or a checksum that did not stick.
func verifyOnDisk(luaPath, iniPath string, built *Built, salt []byte) (error, string) {
	luaBytes, err := os.ReadFile(luaPath)
	if err != nil {
		return err, ""
	}
	iniBytes, err := os.ReadFile(iniPath)
	if err != nil {
		return err, ""
	}
	ini := string(iniBytes)
	if got := iniValue(ini, "script"); got != built.Name+".lua" {
		return fmt.Errorf("%s points at %q instead of %q", iniPath, got, built.Name+".lua"), ""
	}
	checksum := checksumFromIni(ini)
	if len(checksum) != 64 {
		return fmt.Errorf("no 64-character checksum= line in %s", iniPath), ""
	}
	if checksum != built.Checksum {
		return fmt.Errorf("%s carries checksum %s, expected %s", iniPath, checksum, built.Checksum), ""
	}
	sum := sha256.New()
	sum.Write(luaBytes)
	sum.Write(salt)
	if got := hex.EncodeToString(sum.Sum(nil)); got != checksum {
		return fmt.Errorf("checksum on disk does not match sha256(device lua||salt): got %s want %s", got, checksum), ""
	}
	plain := sha256.Sum256(luaBytes)
	return nil, fmt.Sprintf("%s sha256 %s…, checksum recomputed from the file on disk, %d bytes",
		built.Name+".lua", hex.EncodeToString(plain[:])[:12], len(luaBytes))
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".mpc-control-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
