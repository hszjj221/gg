package architecture

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestPackageImportBoundaries(t *testing.T) {
	const module = "github.com/hszjj221/gg/"
	// Executables own their composition roots. Shared assembly belongs in
	// bootstrap, which each composition root can use independently.
	allowed := map[string][]string{
		module + "internal/cliapp":    {"cmd/gg"},
		module + "internal/daemon":    {"cmd/ggd"},
		module + "internal/bootstrap": {"internal/cliapp", "internal/daemon"},
		// Local digests are invoked by the CLI or scheduler independently of
		// the shared session runtime.
		module + "internal/proactive": {"internal/cliapp", "internal/daemon"},
	}

	forEachProductionFile(t, parser.ImportsOnly, func(path string, fset *token.FileSet, file *ast.File) {
		packageDir := filepath.ToSlash(filepath.Dir(path))
		for _, spec := range file.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if packageDir == "internal/transport/jsonrpc" && importPath == module+"internal/config" {
				t.Errorf("%s:%d imports %s, session inputs belong to the application", path, fset.Position(spec.Pos()).Line, importPath)
			}
			if callers, restricted := allowed[importPath]; restricted && !slices.Contains(callers, packageDir) {
				t.Errorf("%s:%d imports %s, allowed callers: %s", path, fset.Position(spec.Pos()).Line, importPath, strings.Join(callers, ", "))
			}
		}
	})
}

func TestFlockOwnership(t *testing.T) {
	forEachProductionFile(t, 0, func(path string, fset *token.FileSet, file *ast.File) {
		if filepath.ToSlash(filepath.Dir(path)) == "internal/filelock" {
			return
		}

		var aliases []string
		for _, spec := range file.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if importPath != "syscall" && importPath != "golang.org/x/sys/unix" {
				continue
			}
			alias := filepath.Base(importPath)
			if spec.Name != nil {
				alias = spec.Name.Name
			}
			if alias == "." {
				t.Errorf("%s:%d dot imports %s, which hides direct flock usage", path, fset.Position(spec.Pos()).Line, importPath)
			}
			aliases = append(aliases, alias)
		}
		if len(aliases) == 0 {
			return
		}
		ast.Inspect(file, func(node ast.Node) bool {
			selector, ok := node.(*ast.SelectorExpr)
			if ok && selector.Sel.Name == "Flock" {
				pkg, ok := selector.X.(*ast.Ident)
				if ok && pkg.Obj == nil && slices.Contains(aliases, pkg.Name) {
					t.Errorf("%s:%d uses %s.Flock, use internal/filelock", path, fset.Position(selector.Pos()).Line, pkg.Name)
				}
			}
			return true
		})
	})
}

func forEachProductionFile(t *testing.T, mode parser.Mode, check func(string, *token.FileSet, *ast.File)) {
	t.Helper()
	// Read every production source file so platform-specific files receive
	// the same checks on Linux and macOS.
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			name := entry.Name()
			if path != root && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") ||
				name == "testdata" || name == "vendor" || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, mode)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		check(relative, fset, file)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
