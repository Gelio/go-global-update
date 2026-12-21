package updater

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Gelio/go-global-update/internal/gobinaries"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func decodeJSON(t *testing.T, v any) map[string]any {
	t.Helper()
	data, err := json.Marshal(v)
	require.NoError(t, err)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(data, &decoded))
	return decoded
}

func assertKeys(t *testing.T, want []string, object any) {
	t.Helper()
	m, ok := object.(map[string]any)
	require.True(t, ok, "not an object: %#v", object)
	assert.ElementsMatch(t, want, slices.Collect(maps.Keys(m)))
}

func TestReportSchema(t *testing.T) {
	results := []gobinaries.IntrospectionResult{
		{Name: "shfmt", Binary: gobinaries.GoBinary{
			Name: "shfmt", Path: "/gobin/shfmt", PathURL: "mvdan.cc/sh/v3/cmd/shfmt", ModuleURL: "mvdan.cc/sh/v3",
			Version: "v3.4.2", LatestVersion: "v3.4.3", BuildTags: []string{"a"},
			NewerMajor: &gobinaries.NewerMajor{
				Status: gobinaries.NewerMajorAvailable, Module: "mvdan.cc/sh/v4", Package: "mvdan.cc/sh/v4/cmd/shfmt",
				Version: "v4.0.0", Err: errors.New("could not look up mvdan.cc/sh/v5@latest: timeout"),
			},
		}},
		{Name: "src", Binary: gobinaries.GoBinary{
			Name: "src", Path: "/gobin/src", PathURL: "example.com/src", ModuleURL: "example.com/src",
			Version: "v0.1.0", LatestVersion: "v0.2.0", VCS: "git",
			NewerMajor: &gobinaries.NewerMajor{Status: gobinaries.NewerMajorNone},
		}},
		{Name: "gopls", Binary: gobinaries.GoBinary{
			Name: "gopls", Path: "/gobin/gopls", PathURL: "golang.org/x/tools/gopls", ModuleURL: "golang.org/x/tools/gopls",
			Version: "v0.17.0", LatestVersion: "v0.17.0",
		}},
		{Name: "broken", Error: errors.New("boom")},
		{Name: "notes.txt", Error: fmt.Errorf("x: %w", gobinaries.ErrNotGoBinary)},
	}

	t.Run("real run", func(t *testing.T) {
		report := newReport("/gobin", false, false, true, results)
		report.Binaries[0].Install = &ReportInstall{
			Executable: "shfmt", TargetVersion: "v3.4.3", Error: "exit status 1", Output: "boom",
		}
		report.Binaries[0].Problems = append(report.Binaries[0].Problems, ReportProblem{Code: "E005", URL: "u", Hint: "h"})

		decoded := decodeJSON(t, report)

		assertKeys(t, []string{"schemaVersion", "dryRun", "gobin", "binaries", "errors", "skipped"}, decoded)
		assert.Equal(t, 1.0, decoded["schemaVersion"])
		assert.Equal(t, false, decoded["dryRun"])
		assert.Equal(t, "/gobin", decoded["gobin"])

		binaries := decoded["binaries"].([]any)
		require.Len(t, binaries, 3)
		shfmt := binaries[0].(map[string]any)
		assertKeys(t, []string{
			"name", "path", "package", "module", "version", "latestVersion", "status",
			"builtFromSource", "buildTags", "action", "skipReason", "problems", "install", "newerMajor", "pin",
		}, shfmt)
		assert.Equal(t, map[string]any{
			"name": "shfmt", "path": "/gobin/shfmt", "package": "mvdan.cc/sh/v3/cmd/shfmt", "module": "mvdan.cc/sh/v3",
			"version": "v3.4.2", "latestVersion": "v3.4.3", "status": "can-upgrade", "builtFromSource": false,
			"buildTags": []any{"a"}, "action": "upgrade", "skipReason": "",
			"pin":      nil,
			"problems": []any{map[string]any{"code": "E005", "url": "u", "hint": "h"}},
			"install": map[string]any{
				"executable": "shfmt", "targetVersion": "v3.4.3", "succeeded": false,
				"error": "exit status 1", "output": "boom",
			},
			"newerMajor": map[string]any{
				"status": "available", "module": "mvdan.cc/sh/v4", "package": "mvdan.cc/sh/v4/cmd/shfmt",
				"version": "v4.0.0", "error": "could not look up mvdan.cc/sh/v5@latest: timeout",
			},
		}, shfmt)

		src := binaries[1].(map[string]any)
		assert.Equal(t, "skip", src["action"])
		assert.Equal(t, "built-from-source", src["skipReason"])
		assert.Equal(t, true, src["builtFromSource"])
		assert.Equal(t, []any{}, src["buildTags"])
		assert.Equal(t, []any{map[string]any{
			"code": "E001",
			"url":  "https://github.com/Gelio/go-global-update/blob/main/TROUBLESHOOTING.md#e001---binaries-built-from-source",
			"hint": "",
		}}, src["problems"])
		assert.Nil(t, src["install"], "skip")
		assert.Contains(t, src, "install")
		assert.Equal(t, map[string]any{
			"status": "none", "module": "", "package": "", "version": "", "error": "",
		}, src["newerMajor"])

		gopls := binaries[2].(map[string]any)
		assert.Equal(t, "none", gopls["action"])
		assert.Equal(t, "up-to-date", gopls["status"])
		assert.Equal(t, []any{}, gopls["problems"])
		assert.Nil(t, gopls["install"], "none")
		assert.Nil(t, gopls["newerMajor"], "not checked")
		assert.Contains(t, gopls, "newerMajor")

		assert.Equal(t, []any{map[string]any{"name": "broken", "path": filepath.Join("/gobin", "broken"), "error": "boom"}}, decoded["errors"])
		assert.Equal(t, []any{map[string]any{"name": "notes.txt", "path": filepath.Join("/gobin", "notes.txt"), "reason": "not-go-binary"}}, decoded["skipped"])
	})

	t.Run("dry run", func(t *testing.T) {
		decoded := decodeJSON(t, newReport("/gobin", true, false, true, results))

		assert.Equal(t, true, decoded["dryRun"])
		for _, b := range decoded["binaries"].([]any) {
			assert.Nil(t, b.(map[string]any)["install"])
		}
	})

	t.Run("named non-Go file is an error", func(t *testing.T) {
		decoded := decodeJSON(t, newReport("/gobin", true, false, false, results))

		assert.Len(t, decoded["errors"], 2)
		assert.Equal(t, []any{}, decoded["skipped"])
	})

	t.Run("force", func(t *testing.T) {
		report := newReport("/gobin", false, true, true, results)

		assert.Equal(t, ActionReinstall, report.Binaries[2].Action)
	})
}

func TestEmptyReport(t *testing.T) {
	var out bytes.Buffer
	require.NoError(t, renderJSON(&out, newReport("/gobin", false, false, true, nil)))

	assert.JSONEq(t, `{"schemaVersion": 1, "dryRun": false, "gobin": "/gobin", "binaries": [], "errors": [], "skipped": []}`, out.String())
	assert.True(t, strings.HasPrefix(out.String(), "{\n  \"schemaVersion\": 1,\n"), "indented:\n%s", out.String())
	assert.True(t, strings.HasSuffix(out.String(), "}\n"), "trailing newline")
}

func TestRenderJSONDoesNotEscapeHTML(t *testing.T) {
	report := newReport("/gobin", false, false, true, nil)
	report.Errors = append(report.Errors, ReportError{Name: "x", Error: "a <b> & c"})
	var out bytes.Buffer

	require.NoError(t, renderJSON(&out, report))

	assert.Contains(t, out.String(), `"a <b> & c"`)
}

func TestStatusValues(t *testing.T) {
	assert.Equal(t, "unknown", string(gobinaries.StatusUnknown))
	assert.Equal(t, "up-to-date", string(gobinaries.StatusUpToDate))
	assert.Equal(t, "can-upgrade", string(gobinaries.StatusCanUpgrade))
	assert.Equal(t, "ahead", string(gobinaries.StatusAhead))
}

func TestNewerMajorStatusValues(t *testing.T) {
	assert.Equal(t, "available", string(gobinaries.NewerMajorAvailable))
	assert.Equal(t, "none", string(gobinaries.NewerMajorNone))
	assert.Equal(t, "unknown", string(gobinaries.NewerMajorUnknown))
}
