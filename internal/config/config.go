// Package config stores the user's version pins.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

type Pin struct {
	Module  string `json:"module"`
	Version string `json:"version"`
	Note    string `json:"note,omitempty"`
}

type Config struct {
	Version int            `json:"version"`
	Pins    map[string]Pin `json:"pins"`
}

func Path(override string) (string, error) {
	if override != "" {
		return override, nil
	}
	if path := os.Getenv("GO_GLOBAL_UPDATE_CONFIG"); path != "" {
		return path, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "go-global-update", "config.json"), nil
}

// BinaryName is the key used in the configuration.
func BinaryName(name string) string {
	return binaryName(name, runtime.GOOS)
}

func binaryName(name, goos string) string {
	name = filepath.Base(name)
	if goos == "windows" && strings.EqualFold(filepath.Ext(name), ".exe") {
		name = name[:len(name)-4]
	}
	return name
}

// EqualNames compares binary names using the platform's pin matching rules.
func EqualNames(a, b string) bool {
	return equalNames(a, b, runtime.GOOS)
}

func equalNames(a, b, goos string) bool {
	a, b = binaryName(a, goos), binaryName(b, goos)
	if goos == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// FindPin returns the stored key and pin for a binary name.
func FindPin(pins map[string]Pin, name string) (string, Pin, bool) {
	for key, pin := range pins {
		if EqualNames(key, name) {
			return key, pin, true
		}
	}
	return "", Pin{}, false
}

// ValidQuery accepts canonical semantic versions and major or minor prefixes.
func ValidQuery(query string) bool {
	return semver.IsValid(query) && semver.Build(query) == "" &&
		(semver.Canonical(query) == query || strings.Count(query, ".") < 2)
}

// MatchesQuery reports whether Go resolved a pin to an allowed version.
func MatchesQuery(query, version string) bool {
	if !ValidQuery(query) || !semver.IsValid(version) {
		return false
	}
	if semver.Canonical(query) == query {
		// Go adds +incompatible to v2+ versions of modules without go.mod.
		return query == strings.TrimSuffix(version, "+incompatible")
	}
	return module.CanonicalVersion(version) == version &&
		!module.IsPseudoVersion(version) &&
		strings.HasPrefix(version, query+".")
}

func Load(path string) (Config, error) {
	cfg, err := load(path)
	if err != nil {
		return Config{}, fmt.Errorf("could not load config %s: %w", path, err)
	}
	return cfg, nil
}

func load(path string) (Config, error) {
	cfg := Config{Version: 1, Pins: map[string]Pin{}}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		// A dangling symlink is a config the user meant to have, so it is an
		// error rather than an empty config.
		if _, err := resolvePath(path); err != nil {
			return Config{}, err
		}
		return cfg, nil
	}
	if err != nil {
		return Config{}, err
	}
	defer f.Close()
	cfg.Version = 0
	decoder := json.NewDecoder(f)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil {
		return Config{}, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return Config{}, errors.New("unexpected data after config object")
	}
	if cfg.Version != 1 {
		return Config{}, fmt.Errorf("unsupported config version %d", cfg.Version)
	}
	if cfg.Pins == nil {
		cfg.Pins = map[string]Pin{}
	}
	seen := map[string]Pin{}
	for name, pin := range cfg.Pins {
		if key, _, ok := FindPin(seen, name); ok {
			return Config{}, fmt.Errorf("colliding pin keys %q and %q", key, name)
		}
		seen[name] = pin
		if pin.Module == "" || !ValidQuery(pin.Version) {
			return Config{}, fmt.Errorf("invalid pin for %q", name)
		}
	}
	return cfg, nil
}

func (cfg Config) Save(path string) error {
	if err := cfg.save(path); err != nil {
		return fmt.Errorf("could not save config %s: %w", path, err)
	}
	return nil
}

// resolvePath follows existing symlinks and rejects dangling ones.
func resolvePath(path string) (string, error) {
	// Windows resolves ".." before it looks up a path, so there the path is
	// cleaned first, as the system would.
	if runtime.GOOS == "windows" {
		path = filepath.Clean(path)
	}
	resolved, evalErr := filepath.EvalSymlinks(path)
	if evalErr == nil {
		// EvalSymlinks accepts a Windows volume root without checking that
		// it exists.
		if _, err := os.Stat(resolved); errors.Is(err, os.ErrNotExist) {
			return "", errors.New("config path is a symlink to a missing file")
		}
		return resolved, nil
	}
	if !errors.Is(evalErr, os.ErrNotExist) {
		return "", evalErr
	}
	// A missing file or directory can be created, but a symlink with a
	// missing target cannot be safely resolved. Check each existing prefix
	// from the start of the path, without cleaning it, so that a ".." after a
	// dangling symlink cannot hide it.
	prefix := filepath.VolumeName(path)
	rest := path[len(prefix):]
	for rest != "" {
		i := 0
		for i < len(rest) && !os.IsPathSeparator(rest[i]) {
			i++
		}
		if i == 0 {
			i = 1
		}
		prefix, rest = prefix+rest[:i], rest[i:]
		if os.IsPathSeparator(prefix[len(prefix)-1]) {
			continue
		}
		info, err := os.Lstat(prefix)
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			continue
		}
		// Stat, unlike EvalSymlinks, also checks that a target that is a
		// volume root exists.
		if _, err := os.Stat(prefix); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return "", err
			}
			if rest == "" {
				return "", errors.New("config path is a symlink to a missing file")
			}
			return "", fmt.Errorf("%s is a symlink to a missing file", prefix)
		}
		if rest == "" {
			// Every prefix exists, yet the path could not be resolved, such as
			// through a Windows junction: writing to it could replace a link.
			return "", evalErr
		}
	}
	return path, nil
}

func (cfg Config) save(path string) error {
	path, err := resolvePath(path)
	if err != nil {
		return err
	}
	mode := os.FileMode(0o600)
	info, err := os.Stat(path)
	if err == nil {
		mode = info.Mode().Perm()
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".config-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := f.Chmod(mode); err != nil {
		f.Close()
		return err
	}
	encoder := json.NewEncoder(f)
	encoder.SetIndent("", "  ")
	err = encoder.Encode(cfg)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
