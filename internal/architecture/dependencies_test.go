package architecture

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestCompositionRootImports(t *testing.T) {
	const module = "github.com/hszjj221/gg/"
	// Executables own their composition roots. Shared assembly belongs in
	// bootstrap, which each composition root can use independently.
	allowed := map[string][]string{
		module + "internal/cliapp":    {"cmd/gg"},
		module + "internal/daemon":    {"cmd/ggd"},
		module + "internal/bootstrap": {"internal/cliapp", "internal/daemon"},
	}

	// Read imports from every production source file so platform-specific
	// entry points receive the same check on Linux and macOS.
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
		file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		packageDir := filepath.ToSlash(filepath.Dir(relative))
		for _, spec := range file.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			if callers, restricted := allowed[importPath]; restricted && !slices.Contains(callers, packageDir) {
				t.Errorf("%s:%d imports %s, allowed callers: %s", relative, fset.Position(spec.Pos()).Line, importPath, strings.Join(callers, ", "))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
