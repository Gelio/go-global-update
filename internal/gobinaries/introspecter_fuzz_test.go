package gobinaries

import (
	"strings"
	"testing"
	"unicode"
)

// asciiSpace is what the Go regexp `\s` class matches. `\v` is not part of it.
const asciiSpace = " \t\n\f\r"

func FuzzParseModuleInfo(f *testing.F) {
	// Go 1.26 output: tab-separated, with build settings.
	f.Add("/bin/hello: go1.26.0\n" +
		"\tpath\texample.com/hello/cmd/hello\n" +
		"\tmod\texample.com/hello\tv1.0.0\th1:abc=\n" +
		"\tbuild\t-buildmode=exe\n" +
		"\tbuild\t-compiler=gc\n" +
		"\tbuild\t-tags=a,b\n")
	// Go 1.18 binary built with `go build`: no mod line.
	f.Add("/bin/hello: go1.18\n" +
		"\tpath\tcommand-line-arguments\n" +
		"\tbuild\t-compiler=gc\n")
	f.Add("x: go1.17\n")
	// Go 1.17 output: space-indented.
	f.Add(`
shfmt: go1.17
        path    mvdan.cc/sh/v3/cmd/shfmt
        mod     mvdan.cc/sh/v3  v3.4.2  h1:d3TKODXfZ1bjWU/StENN+GDg5xOzNu5+C8AEu405E5U=
        dep     mvdan.cc/editorconfig   v0.2.0  h1:XL+7ys6ls/RKrkUNFQvEwIvNHh+JKx8Mj1pUV5wQxQE=
`)
	// A build setting containing " mod " and " path " (e.g. from -ldflags),
	// which must not override the module path.
	f.Add("/bin/shfmt: go1.26.0\n" +
		"\tpath\tmvdan.cc/sh/v3/cmd/shfmt\n" +
		"\tmod\tmvdan.cc/sh/v3\tv3.4.2\th1:abc=\n" +
		"\tbuild\t-ldflags=\"-X main.note=x mod b v9.9.9 path c\"\n")

	f.Fuzz(func(t *testing.T, output string) {
		info := findModuleURLInModuleOutput(output)
		tags := findBuildTagsInModuleOutput(output)

		if info != nil {
			if info.pathURL == "" {
				t.Errorf("empty pathURL for non-nil result of %q", output)
			}
			for name, value := range map[string]string{
				"pathURL":   info.pathURL,
				"moduleURL": info.moduleURL,
				"version":   info.version,
			} {
				if strings.ContainsAny(value, asciiSpace) {
					t.Errorf("%s %q contains whitespace for %q", name, value, output)
				}
			}
			// The parser reads keys only at the line start, so a value never
			// comes from inside another line, such as a build setting.
			if !hasKeyLine(output, "path", info.pathURL) {
				t.Errorf("pathURL %q does not come from a path line in %q", info.pathURL, output)
			}
			if info.moduleURL != "" && !hasKeyLine(output, "mod", info.moduleURL) {
				t.Errorf("moduleURL %q does not come from a mod line in %q", info.moduleURL, output)
			}
		}

		for _, tag := range tags {
			if tag == "" || strings.Contains(tag, ",") {
				t.Errorf("invalid build tag %q in %q for %q", tag, tags, output)
			}
		}
	})
}

func FuzzModuleInfoRoundTrip(f *testing.F) {
	f.Add("example.com/hello/cmd/hello", "example.com/hello", "v1.0.0", "a,b")
	f.Add("command-line-arguments", "example.com/x", "(devel)", "")

	f.Fuzz(func(t *testing.T, path, mod, version, tags string) {
		if !validToken(path) || !validToken(mod) || !validToken(version) {
			t.Skip()
		}
		if tags != "" {
			for part := range strings.SplitSeq(tags, ",") {
				if !validToken(part) {
					t.Skip()
				}
			}
		}

		output := "bin: go1.26.0\n" +
			"\tpath\t" + path + "\n" +
			"\tmod\t" + mod + "\t" + version + "\th1:x=\n" +
			"\tbuild\t-compiler=gc\n"
		if tags != "" {
			output += "\tbuild\t-tags=" + tags + "\n"
		}

		info := findModuleURLInModuleOutput(output)
		if info == nil {
			t.Fatalf("no module info parsed from %q", output)
		}
		if info.pathURL != path || info.moduleURL != mod || info.version != version {
			t.Errorf("got (%q, %q, %q), want (%q, %q, %q) from %q",
				info.pathURL, info.moduleURL, info.version, path, mod, version, output)
		}

		if got := strings.Join(findBuildTagsInModuleOutput(output), ","); got != tags {
			t.Errorf("got tags %q, want %q from %q", got, tags, output)
		}
	})
}

// hasKeyLine reports whether output has a line that is indented, then key,
// whitespace and value as a whole field.
func hasKeyLine(output, key, value string) bool {
	for _, line := range strings.Split(output, "\n") {
		rest := strings.TrimLeft(line, asciiSpace)
		if len(rest) == len(line) {
			continue
		}
		rest, ok := strings.CutPrefix(rest, key)
		if !ok {
			continue
		}
		field := strings.TrimLeft(rest, asciiSpace)
		if len(field) == len(rest) {
			continue
		}
		if after, ok := strings.CutPrefix(field, value); ok && (after == "" || strings.ContainsRune(asciiSpace, rune(after[0]))) {
			return true
		}
	}

	return false
}

func validToken(s string) bool {
	return s != "" && !strings.ContainsFunc(s, unicode.IsSpace)
}
