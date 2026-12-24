// Package boundary checks the module rules of the PRD (AC21).
package boundary

import (
	"go/build"
	"os"
	"strings"
	"testing"
)

const internalPrefix = "mpbench/servers/go/internal/"

// Each module can import only the modules in its list, plus the shared base (mpbench/protocol...).
var allowedModules = map[string][]string{
	"app":         {"transport", "session", "matchmaking", "match", "games"},
	"transport":   {},
	"session":     {"transport"},
	"matchmaking": {"session", "match"},
	"match":       {},
	"games":       {"match"},
}

func TestModuleBoundaries(t *testing.T) {
	entries, err := os.ReadDir("../internal")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		allowed, known := allowedModules[entry.Name()]
		if !known {
			t.Errorf("module %q is not in the boundary table", entry.Name())
			continue
		}
		pkg, err := build.ImportDir("../internal/"+entry.Name(), 0)
		if err != nil {
			t.Fatal(err)
		}
		imports := append(append([]string{}, pkg.Imports...), pkg.TestImports...)
		for _, imported := range imports {
			checkImport(t, entry.Name(), imported, allowed)
		}
	}
}

func checkImport(t *testing.T, module, imported string, allowed []string) {
	t.Helper()
	if !strings.HasPrefix(imported, internalPrefix) {
		return
	}
	target := strings.TrimPrefix(imported, internalPrefix)
	for _, permitted := range allowed {
		if target == permitted {
			return
		}
	}
	t.Errorf("module %q must not import module %q", module, target)
}
