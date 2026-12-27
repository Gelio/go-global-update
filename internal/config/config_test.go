package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	for _, tc := range []struct {
		name, data string
		fail       bool
	}{
		{"missing", "", false},
		{"valid", `{"version":1,"pins":{"hello":{"module":"example.com/hello","version":"v1","note":"hello"}}}`, false},
		{"unknown top-level", `{"version":1,"unexpected":true}`, true},
		{"unknown", `{"version":1,"pins":{"hello":{"module":"example.com/hello","version":"v1","extra":true}}}`, true},
		{"version", `{"version":2}`, true},
		{"json", "{", true},
		{"trailing", `{"version":1} {}`, true},
		{"query", `{"version":1,"pins":{"hello":{"module":"example.com/hello","version":"latest"}}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			if tc.data != "" {
				if err := os.WriteFile(path, []byte(tc.data), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			cfg, err := Load(path)
			if (err != nil) != tc.fail {
				t.Fatalf("Load: %v", err)
			}
			if err != nil && !strings.Contains(err.Error(), path) {
				t.Fatal(err)
			}
			if !tc.fail && cfg.Pins == nil {
				t.Fatal("nil pins")
			}
			if tc.name == "valid" && cfg.Pins["hello"].Note != "hello" {
				t.Fatal(cfg)
			}
		})
	}
}

func TestSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.json")
	cfg := Config{Version: 1, Pins: map[string]Pin{"hello": {Module: "example.com/hello", Version: "v1"}}}
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	old, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Pins["hello"] = Pin{Module: "example.com/hello", Version: "v1.0"}
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got.Pins["hello"] != cfg.Pins["hello"] {
		t.Fatalf("%v %v", got, err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatal(info.Mode())
		}
		if os.SameFile(info, old) {
			t.Fatal("file was overwritten in place")
		}
		dir, err := os.Stat(filepath.Dir(path))
		if err != nil {
			t.Fatal(err)
		}
		if dir.Mode().Perm() != 0o700 {
			t.Fatal(dir.Mode())
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(data), "\n") || !strings.Contains(string(data), "\n  \"pins\"") {
		t.Fatal(string(data))
	}
}

func TestValidQuery(t *testing.T) {
	for _, q := range []string{"v1", "v0.139", "v0.16.2", "v1.2.3-rc.1"} {
		if !ValidQuery(q) {
			t.Errorf("rejected %q", q)
		}
	}
	for _, q := range []string{"v2.0.0+incompatible", "v1.2.3+custom", "latest", "upgrade", "patch", "main", "version", "<v2", ">=v1", "v01", "v1.2.x", ""} {
		if ValidQuery(q) {
			t.Errorf("accepted %q", q)
		}
	}
}

func TestPath(t *testing.T) {
	t.Setenv("GO_GLOBAL_UPDATE_CONFIG", "")
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	path, err := Path("")
	if err != nil || path != filepath.Join(dir, "go-global-update", "config.json") {
		t.Fatalf("%q: %v", path, err)
	}
	t.Setenv("GO_GLOBAL_UPDATE_CONFIG", "env.json")
	path, err = Path("")
	if err != nil || path != "env.json" {
		t.Fatalf("%q: %v", path, err)
	}
	path, err = Path("flag.json")
	if err != nil || path != "flag.json" {
		t.Fatalf("%q: %v", path, err)
	}
}

func TestSaveSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix symlink and permissions")
	}
	target := filepath.Join(t.TempDir(), "target.json")
	link := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(target, []byte(`{"version":1}`), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Version: 1, Pins: map[string]Pin{"hello": {Module: "example.com/hello", Version: "v1"}}}
	if err := cfg.Save(link); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink replaced: %v %v", info, err)
	}
	info, err = os.Stat(target)
	if err != nil || info.Mode().Perm() != 0o640 {
		t.Fatalf("target permissions: %v %v", info, err)
	}
	got, err := Load(target)
	if err != nil || got.Pins["hello"] != cfg.Pins["hello"] {
		t.Fatalf("target: %v %v", got, err)
	}
}

func TestPlatformNames(t *testing.T) {
	for _, tc := range []struct {
		goos, a, b string
		match      bool
	}{
		{"windows", "./hello.EXE", "HELLO", true},
		{"darwin", "./hello", "HELLO", false},
		{"linux", "./hello", "HELLO", false},
		{"linux", "./hello", "hello", true},
		{"darwin", "hello.exe", "hello", false},
	} {
		if got := equalNames(tc.a, tc.b, tc.goos); got != tc.match {
			t.Errorf("%s: %q and %q match: %v", tc.goos, tc.a, tc.b, got)
		}
	}
	if got := binaryName("hello.EXE", "windows"); got != "hello" {
		t.Errorf("Windows name: %q", got)
	}
}

func TestMatchesQuery(t *testing.T) {
	for _, tc := range []struct {
		query, version string
		match          bool
	}{
		{"v1", "v1.2.3", true},
		{"v1", "v1.2", false},
		{"v1.2", "v1.2.3", true},
		{"v1.2", "v1.20.3", false},
		{"v1", "v2.0.0", false},
		{"v1", "v1.2.3-rc.1", true},
		{"v1.2", "v1.2.3-rc.1", true},
		{"v1.2", "v1.20.3-rc.1", false},
		{"v1", "v1.2.3-0.20200101000000-abcdefabcdef", false},
		{"v1.2.3", "v1.2.4", false},
		{"v1.2.3-rc.1", "v1.2.3-rc.1", true},
		{"v2.0.0", "v2.0.0+incompatible", true},
		{"v2", "v2.0.0+incompatible", true},
		{"v2.0.0", "v2.0.0+custom", false},
	} {
		if got := MatchesQuery(tc.query, tc.version); got != tc.match {
			t.Errorf("%s matches %s: %v", tc.query, tc.version, got)
		}
	}
}

func TestLoadCollidingPins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	data := `{"version":1,"pins":{"hello":{"module":"example.com/hello","version":"v1"},"HELLO":{"module":"example.com/hello","version":"v1"}}}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path)
	if (err != nil) != (runtime.GOOS == "windows") {
		t.Fatalf("Load: %v", err)
	}
}

// A config path that is a dangling symlink is an error, not a missing config:
// treating it as missing would update binaries as if nothing were pinned.
func TestLoadDanglingSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix symlink")
	}
	dir := t.TempDir()
	link := filepath.Join(dir, "config.json")
	if err := os.Symlink("target.json", link); err != nil {
		t.Fatal(err)
	}
	chain := filepath.Join(dir, "chain.json")
	if err := os.Symlink(link, chain); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{link, chain} {
		_, err := Load(path)
		if err == nil || !strings.Contains(err.Error(), "config path is a symlink to a missing file") || !strings.Contains(err.Error(), path) {
			t.Fatalf("Load(%q): %v", path, err)
		}
	}

	// A dangling symlink to a directory is reported by name, also when a ".."
	// after it would hide it from a cleaned path.
	danglingDir := filepath.Join(dir, "configdir")
	if err := os.Symlink("missingdir", danglingDir); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		filepath.Join(danglingDir, "config.json"),
		danglingDir + string(filepath.Separator) + ".." + string(filepath.Separator) + "other.json",
	} {
		_, err := Load(path)
		if err == nil || !strings.Contains(err.Error(), danglingDir+" is a symlink to a missing file") {
			t.Fatalf("Load(%q): %v", path, err)
		}
	}

	// A missing config in a symlinked directory that exists is empty.
	realDir := filepath.Join(dir, "real")
	if err := os.Mkdir(realDir, 0o700); err != nil {
		t.Fatal(err)
	}
	linkedDir := filepath.Join(dir, "linked")
	if err := os.Symlink("real", linkedDir); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(filepath.Join(linkedDir, "config.json"))
	if err != nil || cfg.Version != 1 || len(cfg.Pins) != 0 {
		t.Fatalf("Load(linked): %+v %v", cfg, err)
	}
}

// A config whose directories do not exist yet is empty.
func TestLoadMissing(t *testing.T) {
	dir := t.TempDir()
	for _, path := range []string{
		filepath.Join(dir, "config.json"),
		filepath.Join(dir, "missing", "nested", "config.json"),
	} {
		cfg, err := Load(path)
		if err != nil || cfg.Version != 1 || len(cfg.Pins) != 0 {
			t.Fatalf("Load(%q): %+v %v", path, cfg, err)
		}
	}
}

func TestSaveDanglingSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix symlink and permissions")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "target.json")
	link := filepath.Join(dir, "config.json")
	if err := os.Symlink("target.json", link); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Version: 1, Pins: map[string]Pin{"hello": {Module: "example.com/hello", Version: "v1"}}}
	chain := filepath.Join(dir, "chain.json")
	if err := os.Symlink(link, chain); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{link, chain} {
		err := cfg.Save(path)
		if err == nil || !strings.Contains(err.Error(), "config path is a symlink to a missing file") || !strings.Contains(err.Error(), path) {
			t.Fatalf("Save(%q): %v", path, err)
		}
	}
	nested := filepath.Join(link, "config.json")
	if err := cfg.Save(nested); err == nil || !strings.Contains(err.Error(), link+" is a symlink to a missing file") {
		t.Fatalf("Save(%q): %v", nested, err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("unexpected target: %v", err)
	}
}
