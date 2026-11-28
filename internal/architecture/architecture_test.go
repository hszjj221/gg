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
		"scheduler": {"agent", "cliapp", "daemon", "transport"},
		"session":   {"cliapp", "daemon", "transport"},
		"cliapp":    {"daemon", "transport"},
		"daemon":    {"cliapp"},
		"transport": {"config"},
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
		filesystemImports := map[string]string{}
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
			if imported == "syscall" || imported == "golang.org/x/sys/unix" || imported == "os" {
				alias := path.Base(imported)
				if spec.Name != nil {
					alias = spec.Name.Name
				}
				filesystemImports[alias] = imported
			}
		}
		if len(filesystemImports) == 0 {
			return nil
		}
		ast.Inspect(file, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.SelectorExpr:
				if pkg, ok := n.X.(*ast.Ident); ok {
					checkFilesystemCall(t, fileSet.Position(n.Pos()), owner, filesystemImports[pkg.Name], n.Sel.Name)
				}
			case *ast.Ident:
				if dotImport := filesystemImports["."]; dotImport != "" {
					checkFilesystemCall(t, fileSet.Position(n.Pos()), owner, dotImport, n.Name)
				}
			}
			return true
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func checkFilesystemCall(t *testing.T, position token.Position, owner, imported, name string) {
	switch {
	case name == "Flock" && (imported == "syscall" || imported == "golang.org/x/sys/unix") && owner != "filelock":
		t.Errorf("%s must use internal/filelock to take flock locks", position)
	case name == "Rename" && imported == "os" && owner != "atomicfile":
		switch position.Filename {
		case "internal/session/lock.go", "internal/memory/store.go":
			// Moving a stale lock or legacy file is not a file replacement.
			return
		default:
			t.Errorf("%s must use internal/atomicfile for file replacement", position)
		}
	}
}
