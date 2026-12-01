package store

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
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

// The code whose deletes of a membership are checked, the one file allowed to make one, and the
// function in it that must hold that delete.
var (
	membershipRoots   = []string{"..", "../../cmd"}
	guardedRemoval    = filepath.Join("internal", "store", "decisions.go")
	guardedFunction   = "(*Tx).RemoveMembership"
	membershipDeletes = regexp.MustCompile("(?is)\\bdelete\\b.*?\\bfrom\\s+(?:\\w+\\.)?[\"'`\\[]?project_members\\b")
)

// A deleteSite is where a string expression deletes from project_members, and the function
// (with its receiver) that holds it, or "" at package level.
type deleteSite struct {
	pos, function string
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

// stringConsts returns the string constants file declares, at any level, by name.
func stringConsts(file *ast.File) map[string]string {
	consts := map[string]string{}
	// Constants may name each other, so resolve until nothing new is learned.
	for changed := true; changed; {
		changed = false
		ast.Inspect(file, func(n ast.Node) bool {
			decl, ok := n.(*ast.GenDecl)
			if !ok || decl.Tok != token.CONST {
				return true
			}
			for _, spec := range decl.Specs {
				vs := spec.(*ast.ValueSpec)
				for i, name := range vs.Names {
					if _, known := consts[name.Name]; known || i >= len(vs.Values) {
						continue
					}
					if v, ok := stringValue(vs.Values[i], consts); ok {
						consts[name.Name], changed = v, true
					}
				}
			}
			return true
		})
	}
	return consts
}

// stringValue folds e when it is a string literal, a known constant, or a sum of those.
func stringValue(e ast.Expr, consts map[string]string) (string, bool) {
	switch e := e.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(e.Value)
		return s, err == nil
	case *ast.Ident:
		s, ok := consts[e.Name]
		return s, ok
	case *ast.ParenExpr:
		return stringValue(e.X, consts)
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		x, ok := stringValue(e.X, consts)
		if !ok {
			return "", false
		}
		y, ok := stringValue(e.Y, consts)
		return x + y, ok
	}
	return "", false
}

// membershipDeleteSites returns where the string expressions in file delete from
// project_members: literals, and sums of literals and the file's string constants, each folded
// whole. A lone constant name is not a site; its declaration is.
func membershipDeleteSites(fset *token.FileSet, file *ast.File) []deleteSite {
	consts := stringConsts(file)
	var sites []deleteSite
	visit := func(root ast.Node, function string) {
		ast.Inspect(root, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BasicLit, *ast.BinaryExpr:
				if b, ok := n.(*ast.BinaryExpr); ok && b.Op != token.ADD {
					return true
				}
				s, ok := stringValue(n.(ast.Expr), consts)
				if !ok {
					return true
				}
				if membershipDeletes.MatchString(s) {
					sites = append(sites, deleteSite{fset.Position(n.Pos()).String(), function})
				}
				return false
			}
			return true
		})
	}
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok {
			visit(fn, functionName(fn))
			continue
		}
		visit(decl, "")
	}
	return sites
}

// forbiddenDeletes returns the deletes in the file at path that are not the guarded removal's,
// and how many are.
func forbiddenDeletes(fset *token.FileSet, path string, file *ast.File) (bad []string, guarded int) {
	abs, err := filepath.Abs(path)
	inGuardedFile := err == nil && strings.HasSuffix(abs, string(filepath.Separator)+guardedRemoval)
	for _, site := range membershipDeleteSites(fset, file) {
		if inGuardedFile && site.function == guardedFunction {
			guarded++
			continue
		}
		bad = append(bad, site.pos)
	}
	return bad, guarded
}

func TestNoProductionCodeDeletesAMembershipOutsideTheGuardedRemoval(t *testing.T) {
	guarded := 0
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
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			bad, n := forbiddenDeletes(fset, path, file)
			guarded += n
			for _, site := range bad {
				t.Errorf("%s: deletes a membership outside %s", site, guardedFunction)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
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
	} {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "a.go", "package p\n\n"+c.src+"\n", 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := membershipDeleteSites(fset, file); len(got) != c.want {
			t.Errorf("%s: found %v, want %d", c.src, got, c.want)
		}
	}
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
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, c.path, "package p\n\n"+c.src+"\n", 0)
			if err != nil {
				t.Fatal(err)
			}
			if bad, guarded := forbiddenDeletes(fset, c.path, file); len(bad) != c.bad || guarded != c.guarded {
				t.Fatalf("bad %v, guarded %d; want %d bad, %d guarded", bad, guarded, c.bad, c.guarded)
			}
		})
	}
}
