package minikv_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"minikv"
)

// exportedNames returns every name that a program which imports the
// package can use, read from the source files in the directory of the
// package: the exported constants, variables, functions and types, the
// exported methods of those types, and the exported fields of the structs
// among them, as Type.Name for the last two.
func exportedNames(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	fset := token.NewFileSet()
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, entry.Name(), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				if !decl.Name.IsExported() {
					continue
				}
				if decl.Recv == nil {
					names = append(names, decl.Name.Name)
					continue
				}
				receiver := decl.Recv.List[0].Type
				if star, ok := receiver.(*ast.StarExpr); ok {
					receiver = star.X
				}
				if ident, ok := receiver.(*ast.Ident); ok && ident.IsExported() {
					names = append(names, ident.Name+"."+decl.Name.Name)
				}
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					switch spec := spec.(type) {
					case *ast.ValueSpec:
						for _, name := range spec.Names {
							if name.IsExported() {
								names = append(names, name.Name)
							}
						}
					case *ast.TypeSpec:
						if !spec.Name.IsExported() {
							continue
						}
						names = append(names, spec.Name.Name)
						if fields, ok := spec.Type.(*ast.StructType); ok {
							for _, field := range fields.Fields.List {
								for _, name := range field.Names {
									if name.IsExported() {
										names = append(names, spec.Name.Name+"."+name.Name)
									}
								}
							}
						}
					}
				}
			}
		}
	}
	slices.Sort(names)
	return names
}

// README.md names every part of the library that a program can use, each
// in a row of its own in the tables of the section on the library: a row
// starts with the name in backquotes, a method or a field with the name of
// its type before it, as in `DB.Put(key, value)`.
func TestReadmeNamesTheWholeLibrary(t *testing.T) {
	readme := string(mustReadFile(t, "README.md"))
	names := exportedNames(t)
	if len(names) < 35 || !slices.Contains(names, "DB.Put") || !slices.Contains(names, "Options.Sync") || !slices.Contains(names, "ErrNotFound") {
		t.Fatalf("the source files give only the names %q", names)
	}
	t.Logf("the library exports %d names", len(names))
	for _, name := range names {
		row := regexp.MustCompile("(?m)^\\| `" + regexp.QuoteMeta(name) + "\\b[^`]*` \\|")
		if !row.MatchString(readme) {
			t.Errorf("README.md has no row for %s", name)
		}
	}
	// And no row for a name that the library does not have.
	for _, match := range regexp.MustCompile("(?m)^\\| `([A-Z][A-Za-z]*(?:\\.[A-Z][A-Za-z]*)?)\\b[^`]*` \\|").FindAllStringSubmatch(readme, -1) {
		if !slices.Contains(names, match[1]) {
			t.Errorf("README.md has a row for %s, which the library does not have", match[1])
		}
	}
	if !strings.Contains(readme, "# minikv "+minikv.Version+"\n") {
		t.Errorf("README.md does not start with the version %s", minikv.Version)
	}
}

// The newest entry of CHANGELOG.md that is a release is the one of the
// version that the library says it is.
func TestChangelogHasTheVersion(t *testing.T) {
	changelog := string(mustReadFile(t, "CHANGELOG.md"))
	releases := regexp.MustCompile(`(?m)^## [0-9-]+: minikv ([0-9]+\.[0-9]+\.[0-9]+)$`).FindAllStringSubmatch(changelog, -1)
	if len(releases) == 0 || releases[0][1] != minikv.Version {
		t.Errorf("the releases in CHANGELOG.md are %q, want the newest to be %s", releases, minikv.Version)
	}
}
