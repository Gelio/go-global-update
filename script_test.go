package main

import (
	"encoding/json"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/rogpeppe/go-internal/goproxytest"
	"github.com/rogpeppe/go-internal/gotooltest"
	"github.com/rogpeppe/go-internal/testscript"
)

var update = flag.Bool("update", false, "rewrite expected output in testscript cmp files with the actual output")

func TestMain(m *testing.M) {
	testscript.Main(m, map[string]func(){
		"go-global-update": main,
	})
}

// TestScripts runs testdata/script against fixture modules served by a local
// module proxy, so no test reaches the network.
func TestScripts(t *testing.T) {
	modDir, err := filepath.Abs(filepath.Join("testdata", "mod"))
	if err != nil {
		t.Fatal(err)
	}
	scriptDir, err := filepath.Abs(filepath.Join("testdata", "script"))
	if err != nil {
		t.Fatal(err)
	}
	// On Windows, testscript's `exec` looks a command up in the test
	// process's working directory before $PATH, so a go-global-update.exe
	// left in the package directory by `go build` would shadow the
	// registered command (and Go refuses to run it: "cannot run executable
	// found relative to current directory"). Run from an empty directory,
	// with the paths above made absolute first.
	t.Chdir(t.TempDir())

	for name := range strings.SplitSeq(os.Getenv("GO_GLOBAL_UPDATE_REQUIRE_SHELLS"), ",") {
		if shell := strings.TrimSpace(name); shell != "" {
			if _, err := exec.LookPath(shell); err != nil {
				t.Fatalf("required completion shell %q: %v", shell, err)
			}
		}
	}

	// gotooltest.Setup runs `go list` and `go env` with the host environment
	// before the per-script environment exists; keep a contributor's Go
	// settings from changing the toolchain or the flags it uses.
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("GOFLAGS", "")
	t.Setenv("GO111MODULE", "")
	t.Setenv("GOWORK", "off")

	proxy := goproxytest.NewTestServer(t, modDir, "")

	params := testscript.Params{
		Dir:                 scriptDir,
		RequireExplicitExec: true,
		RequireUniqueNames:  true,
		UpdateScripts:       *update,
		Cmds: map[string]func(ts *testscript.TestScript, neg bool, args []string){
			"jsonget": jsonget,
		},
		Setup: func(env *testscript.Env) error {
			gobin := filepath.Join(env.WorkDir, "gobin")
			env.Setenv("GOBIN", gobin)
			env.Setenv("GO_GLOBAL_UPDATE_CONFIG", filepath.Join(env.WorkDir, "config.json"))
			env.Setenv("GOPROXY", proxy.URL)
			env.Setenv("GOSUMDB", "off")
			env.Setenv("GOTOOLCHAIN", "local")
			if runtime.GOOS == "windows" {
				// testscript starts from an empty env; Winsock needs SYSTEMROOT.
				env.Setenv("SYSTEMROOT", os.Getenv("SYSTEMROOT"))
			}
			return os.Mkdir(gobin, 0o777)
		},
	}
	// gotooltest adds GOROOT, GOCACHE (shared host cache), GOPATH=$WORK/.gopath
	// and the `go` command; our Setup runs after it, so our vars win.
	if err := gotooltest.Setup(&params); err != nil {
		t.Fatal(err)
	}

	testscript.Run(t, params)
}

// jsonget FILE PATH WANT decodes the JSON in FILE (stdout and stderr are the
// last command's output) and compares the value at PATH with WANT. PATH is a
// dotted list of object keys and array indexes, such as
// binaries.0.install.succeeded. Strings compare as is; other values compare
// as JSON (null, true, 1).
func jsonget(ts *testscript.TestScript, neg bool, args []string) {
	if len(args) != 3 {
		ts.Fatalf("usage: jsonget FILE PATH WANT")
	}
	file, path, want := args[0], args[1], args[2]

	var value any
	if err := json.Unmarshal([]byte(ts.ReadFile(file)), &value); err != nil {
		ts.Fatalf("%s is not valid JSON: %v", file, err)
	}

	for _, key := range strings.Split(path, ".") {
		switch node := value.(type) {
		case map[string]any:
			v, ok := node[key]
			if !ok {
				ts.Fatalf("%s: no key %q", path, key)
			}
			value = v
		case []any:
			i, err := strconv.Atoi(key)
			if err != nil || i < 0 || i >= len(node) {
				ts.Fatalf("%s: index %q out of range (length %d)", path, key, len(node))
			}
			value = node[i]
		default:
			ts.Fatalf("%s: cannot look up %q in %v", path, key, value)
		}
	}

	got, ok := value.(string)
	if !ok {
		data, err := json.Marshal(value)
		ts.Check(err)
		got = string(data)
	}

	if neg {
		if got == want {
			ts.Fatalf("%s is %q, want anything else", path, got)
		}
		return
	}
	if got != want {
		ts.Fatalf("%s is %q, want %q", path, got, want)
	}
}
