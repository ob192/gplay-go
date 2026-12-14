package gplay

import (
	"go/build"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

const modulePath = "github.com/ob192/gplay-go"

// moduleDeps is the module map: which of this repository's packages each
// package may import (non-test files). Keys and values are paths relative to
// the repository root. A package missing from this map fails the test, so a
// new module must state its dependencies here.
//
// Layers, bottom up:
//
//	leaves     secret securefile device transport pb download bundle
//	services   auth session
//	protocol   api
//	features   checkin play
//	facade     . (package gplay)
//	programs   cmd/gplay tools/*
var moduleDeps = map[string][]string{
	"internal/secret":     {},
	"internal/securefile": {},
	"internal/device":     {},
	"internal/transport":  {},
	"internal/pb":         {},
	"internal/download":   {},
	"internal/bundle":     {},

	"internal/auth":    {"internal/secret", "internal/device", "internal/securefile", "internal/transport"},
	"internal/session": {"internal/secret", "internal/device", "internal/securefile"},

	"internal/api": {"internal/secret", "internal/device", "internal/session", "internal/pb", "internal/transport"},

	"internal/checkin": {"internal/api", "internal/session", "internal/device", "internal/pb", "internal/secret", "internal/transport"},
	"internal/play":    {"internal/api", "internal/session", "internal/pb", "internal/secret", "internal/transport"},

	".": {
		"internal/auth", "internal/session", "internal/device", "internal/secret", "internal/transport",
		"internal/api", "internal/checkin", "internal/play", "internal/download", "internal/bundle",
	},

	// Programs use the public API only.
	"cmd/gplay":           {"."},
	"tools/canary":        {"."},
	"tools/upstreamwatch": {},
}

func TestModuleBoundaries(t *testing.T) {
	seen := map[string]bool{}
	err := filepath.WalkDir(".", func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		name := d.Name()
		if path != "." && (strings.HasPrefix(name, ".") || name == "testdata" || name == "bin" || name == "docs") {
			return filepath.SkipDir
		}
		pkg, err := build.Default.ImportDir(path, 0)
		if err != nil {
			return nil //nolint:nilerr // no Go files here
		}
		rel := filepath.ToSlash(path)
		seen[rel] = true
		allowed, ok := moduleDeps[rel]
		if !ok {
			t.Errorf("%s is not in moduleDeps: add it with the modules it may import", rel)
			return nil
		}
		for _, imp := range pkg.Imports {
			dep, ours := local(imp)
			if ours && !slices.Contains(allowed, dep) {
				t.Errorf("%s imports %s, which moduleDeps does not allow", rel, dep)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var stale []string
	for k := range moduleDeps {
		if !seen[k] {
			stale = append(stale, k)
		}
	}
	sort.Strings(stale)
	for _, k := range stale {
		t.Errorf("moduleDeps lists %s, which has no Go package", k)
	}
}

// local turns an import path of this module into a repository-relative path.
func local(imp string) (string, bool) {
	if imp == modulePath {
		return ".", true
	}
	rest, ok := strings.CutPrefix(imp, modulePath+"/")
	return rest, ok
}
