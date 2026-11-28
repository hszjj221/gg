package architecture

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"strconv"
	"strings"
	"testing"
)

const importRoot = "github.com/hszjj221/gg/internal/"

func TestPackageBoundaries(t *testing.T) {
	// Parse Go files from every platform so these rules also apply to
	// implementations excluded by the host's build tags.
	forbiddenDeps := map[string][]string{
		"agent":     {"cliapp", "daemon", "transport"},
		"app":       {"cliapp", "daemon", "transport"},
		"config":    {"cliapp", "daemon", "transport"},
		"scheduler": {"cliapp", "daemon", "transport"},
		"session":   {"cliapp", "daemon", "transport"},
		"cliapp":    {"daemon", "transport"},
		"daemon":    {"cliapp"},
	}
	files := os.DirFS("../..")
	if err := fs.WalkDir(files, "internal", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return err
		}
		src, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		fileSet := token.NewFileSet()
		file, err := parser.ParseFile(fileSet, name, src, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		owner, _, _ := strings.Cut(strings.TrimPrefix(name, "internal/"), "/")
		flockImports := map[string]bool{}
		for _, spec := range file.Imports {
			imported, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			for _, forbidden := range forbiddenDeps[owner] {
				prefix := importRoot + forbidden
				if imported == prefix || strings.HasPrefix(imported, prefix+"/") {
					t.Errorf("%s must not depend on %s", name, imported)
				}
			}
			if imported == "syscall" || imported == "golang.org/x/sys/unix" {
				alias := path.Base(imported)
				if spec.Name != nil {
					alias = spec.Name.Name
				}
				flockImports[alias] = true
			}
		}
		if owner == "filelock" || len(flockImports) == 0 {
			return nil
		}
		ast.Inspect(file, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.SelectorExpr:
				if pkg, ok := n.X.(*ast.Ident); ok && flockImports[pkg.Name] && n.Sel.Name == "Flock" {
					t.Errorf("%s must use internal/filelock to take flock locks", fileSet.Position(n.Pos()))
				}
			case *ast.Ident:
				if flockImports["."] && n.Name == "Flock" {
					t.Errorf("%s must use internal/filelock to take flock locks", fileSet.Position(n.Pos()))
				}
			}
			return true
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
