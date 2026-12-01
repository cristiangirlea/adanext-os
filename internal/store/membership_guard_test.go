package store

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// removeMember takes user out of project through the guarded removal in one transaction, acting
// as the removed user so the decisions it denies have an existing author.
func removeMember(t *testing.T, s *Store, project, user string) {
	t.Helper()
	if err := s.write(ctx, user, func(tx *Tx) error {
		_, err := tx.RemoveMembership(ctx, project, user, "remove-member", time.Now())
		return err
	}); err != nil {
		t.Fatalf("remove %s from %s: %v", user, project, err)
	}
}

// addCoOwner gives project a second owner, for a test that removes its first: the guarded
// removal refuses the last owner.
func addCoOwner(t *testing.T, s *Store, project string) {
	t.Helper()
	if err := s.CreateUser(ctx, "co-owner", "co-owner"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddMember(ctx, project, "co-owner", "owner"); err != nil {
		t.Fatal(err)
	}
}

// The guard reads the source, so it sees a delete written as a constant string (literals and
// constants, folded by the type checker); SQL built at run time is beyond it.

// The code whose deletes of a membership are checked, the one file allowed to make one, and the
// function in it that must hold that delete. A match stays within one statement.
var (
	membershipRoots   = []string{"..", "../../cmd"}
	membershipGOOS    = []string{"windows", "linux", "darwin"}
	guardedRemoval    = filepath.Join("internal", "store", "decisions.go")
	guardedFunction   = "(*Tx).RemoveMembership"
	membershipDeletes = regexp.MustCompile("(?is)\\bdelete\\b[^;]*?\\bfrom\\s+(?:\\w+\\.)?[\"'`\\[]?project_members\\b")
)

// A deleteSite is where a constant string deletes from project_members, and the function (with
// its receiver) that holds it, or "" at package level.
type deleteSite struct {
	pos      token.Position
	function string
}

// functionName names fn as (*T).Name, T.Name or Name.
func functionName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	switch t := fn.Recv.List[0].Type.(type) {
	case *ast.StarExpr:
		if id, ok := t.X.(*ast.Ident); ok {
			return "(*" + id.Name + ")." + fn.Name.Name
		}
	case *ast.Ident:
		return t.Name + "." + fn.Name.Name
	}
	return fn.Name.Name
}

// namesAConstant reports whether e only names a constant; the constant's declaration is where
// its value is reported.
func namesAConstant(e ast.Expr) bool {
	for {
		p, ok := e.(*ast.ParenExpr)
		if !ok {
			break
		}
		e = p.X
	}
	switch e.(type) {
	case *ast.Ident, *ast.SelectorExpr:
		return true
	}
	return false
}

// noImports refuses every import: the guard needs only a package's own constants, and loading
// the standard library would cost seconds on every run.
type noImports struct{}

func (noImports) Import(path string) (*types.Package, error) {
	return nil, fmt.Errorf("guard: import %q not loaded", path)
}

// packageDeleteSites type-checks one package's files and returns where the value of a maximal
// constant string expression in them deletes from project_members. Type errors, unresolved
// imports among them, leave the package's own constants folded.
func packageDeleteSites(fset *token.FileSet, imports types.Importer, files []*ast.File) []deleteSite {
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}}
	conf := types.Config{Importer: imports, Error: func(error) {}}
	_, _ = conf.Check(files[0].Name.Name, fset, files, info)
	var sites []deleteSite
	visit := func(root ast.Node, function string) {
		ast.Inspect(root, func(n ast.Node) bool {
			e, ok := n.(ast.Expr)
			if !ok {
				return true
			}
			tv, ok := info.Types[e]
			if !ok || tv.Value == nil || tv.Value.Kind() != constant.String {
				return true
			}
			if !namesAConstant(e) && membershipDeletes.MatchString(constant.StringVal(tv.Value)) {
				sites = append(sites, deleteSite{fset.Position(e.Pos()), function})
			}
			return false
		})
	}
	for _, file := range files {
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok {
				visit(fn, functionName(fn))
				continue
			}
			visit(decl, "")
		}
	}
	return sites
}

// forbiddenDeletes returns the sites that are not the guarded removal's delete, and how many are.
func forbiddenDeletes(sites []deleteSite) (bad []string, guarded int) {
	for _, site := range sites {
		abs, err := filepath.Abs(site.pos.Filename)
		if err == nil && strings.HasSuffix(abs, string(filepath.Separator)+guardedRemoval) && site.function == guardedFunction {
			guarded++
			continue
		}
		bad = append(bad, site.pos.String())
	}
	return bad, guarded
}

// productionDeleteSites returns the delete sites of every package under the roots, type-checked
// once for each platform the code builds for, each site once.
func productionDeleteSites(t *testing.T) []deleteSite {
	t.Helper()
	fset := token.NewFileSet()
	parsed := map[string]*ast.File{}
	imports := noImports{}
	seen := map[string]bool{}
	var sites []deleteSite
	for _, goos := range membershipGOOS {
		ctxt := build.Default
		ctxt.GOOS = goos
		packages := map[string][]*ast.File{}
		for _, root := range membershipRoots {
			err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.IsDir() {
					if d.Name() == "testdata" {
						return filepath.SkipDir
					}
					return nil
				}
				if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
					return nil
				}
				if ok, err := ctxt.MatchFile(filepath.Dir(path), d.Name()); err != nil || !ok {
					return err
				}
				file := parsed[path]
				if file == nil {
					if file, err = parser.ParseFile(fset, path, nil, 0); err != nil {
						return err
					}
					parsed[path] = file
				}
				key := filepath.Dir(path) + " " + file.Name.Name
				packages[key] = append(packages[key], file)
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		for _, files := range packages {
			for _, site := range packageDeleteSites(fset, imports, files) {
				if !seen[site.pos.String()] {
					seen[site.pos.String()] = true
					sites = append(sites, site)
				}
			}
		}
	}
	return sites
}

func TestNoProductionCodeDeletesAMembershipOutsideTheGuardedRemoval(t *testing.T) {
	bad, guarded := forbiddenDeletes(productionDeleteSites(t))
	for _, site := range bad {
		t.Errorf("%s: deletes a membership outside %s", site, guardedFunction)
	}
	// The scan must see the guarded removal's own delete, or it proves nothing.
	if guarded != 1 {
		t.Fatalf("found %d deletes in %s of %s, want its one", guarded, guardedFunction, guardedRemoval)
	}
}

func TestNoMigrationDeletesAMembership(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("migrations", "*.sql"))
	if err != nil {
		t.Fatal(err)
	}
	// The scan must see the migrations, or it proves nothing.
	if len(paths) == 0 {
		t.Fatal("no migrations found")
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if loc := membershipDeletes.FindIndex(data); loc != nil {
			line := 1 + strings.Count(string(data[:loc[0]]), "\n")
			t.Errorf("%s:%d: deletes a membership outside %s", path, line, guardedFunction)
		}
	}
}

func TestTheMembershipGuardFindsEachFormOfADelete(t *testing.T) {
	for _, c := range []struct {
		src  string
		want int
	}{
		{"var q = \"DELETE FROM project_members WHERE project=?\"", 1},
		{"var q = `delete\n\tfrom project_members`", 1},
		{"var q = \"DELETE FROM \\\"project_members\\\" WHERE user=?\"", 1},
		{"var q = \"SELECT 1 FROM project_members\"", 0},
		{"var q = \"DELETE FROM project_members_archive\"", 0},
		{"var q = \"DELETE FROM tasks\"", 0},
		{"var q = \"DELETE FROM \" + \"project_members WHERE user=?\"", 1},
		{"const membersTable = \"project_members\"\n\nvar q = \"DELETE FROM \" + membersTable", 1},
		{"func f() { const table = \"project_members\"; _ = (\"DELETE FROM \" + table) + \" WHERE user=?\" }", 1},
		{"const q = \"DELETE FROM project_members\"\n\nvar r = q", 1},
		{"var q = \"DELETE FROM main.project_members\"", 1},
		{"var q = \"DELETE FROM 'project_members'\"", 1},
		{"var q = \"DELETE /*x*/ FROM project_members\"", 1},
		{"var q = \"CREATE TABLE t (p TEXT REFERENCES projects(id) ON DELETE RESTRICT); INSERT INTO t SELECT * FROM project_members\"", 0},
		{"func a() { const table = \"tasks\"; _ = table }\n\nfunc b() { const table = \"project_members\"; _ = \"DELETE FROM \" + table }", 1},
	} {
		if got := sourceDeleteSites(t, map[string]string{"a.go": c.src}); len(got) != c.want {
			t.Errorf("%s: found %v, want %d", c.src, got, c.want)
		}
	}
	// A constant declared in another file of the package still builds a delete.
	got := sourceDeleteSites(t, map[string]string{
		"a.go": "const membersTable = \"project_members\"",
		"b.go": "func f() { _ = \"DELETE FROM \" + membersTable }",
	})
	if len(got) != 1 || filepath.Base(got[0].pos.Filename) != "b.go" || got[0].function != "f" {
		t.Errorf("a constant from another file: found %v, want the delete in b.go's f", got)
	}
}

// sourceDeleteSites type-checks one package made of sources, by file path, each after a package
// clause and an import the checker cannot resolve.
func sourceDeleteSites(t *testing.T, sources map[string]string) []deleteSite {
	t.Helper()
	fset := token.NewFileSet()
	var files []*ast.File
	for path, src := range sources {
		file, err := parser.ParseFile(fset, path, "package p\n\nimport _ \"example.com/unresolved\"\n\n"+src+"\n", 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
	}
	return packageDeleteSites(fset, noImports{}, files)
}

func TestTheMembershipGuardAllowsOnlyTheGuardedFunction(t *testing.T) {
	const del = "\"DELETE FROM project_members WHERE project=? AND user=?\""
	guardedPath := filepath.Join("somewhere", guardedRemoval)
	for _, c := range []struct {
		name, path, src string
		bad, guarded    int
	}{
		{"the guarded removal", guardedPath, "func (tx *Tx) RemoveMembership() { _ = " + del + " }", 0, 1},
		{"another function of the guarded file", guardedPath, "func (tx *Tx) Other() { _ = " + del + " }", 1, 0},
		{"a function of that name without the receiver", guardedPath, "func RemoveMembership() { _ = " + del + " }", 1, 0},
		{"package level in the guarded file", guardedPath, "var q = " + del, 1, 0},
		{"the guarded name in another file", filepath.Join("somewhere", "internal", "store", "identity.go"), "func (tx *Tx) RemoveMembership() { _ = " + del + " }", 1, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			if bad, guarded := forbiddenDeletes(sourceDeleteSites(t, map[string]string{c.path: c.src})); len(bad) != c.bad || guarded != c.guarded {
				t.Fatalf("bad %v, guarded %d; want %d bad, %d guarded", bad, guarded, c.bad, c.guarded)
			}
		})
	}
}
