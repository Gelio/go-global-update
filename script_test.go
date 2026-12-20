package main

import (
	"flag"
	"os"
	"path/filepath"
	"runtime"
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
		Setup: func(env *testscript.Env) error {
			gobin := filepath.Join(env.WorkDir, "gobin")
			env.Setenv("GOBIN", gobin)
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
