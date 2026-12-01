package store

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// removeMember takes user out of project the way the owner channel does: the guarded removal in
// one transaction, acting as the removed user so the decisions it denies have an existing author.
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

// The code whose deletes of a membership are checked, and the one file allowed to make them.
var (
	membershipRoots   = []string{"..", "../../cmd"}
	guardedRemoval    = filepath.Join("internal", "store", "decisions.go")
	membershipDeletes = regexp.MustCompile("(?is)\\bdelete\\s+from\\s+[\"`\\[]?project_members\\b")
)

// membershipDeleteSites returns where the string literals in file delete from project_members.
func membershipDeleteSites(fset *token.FileSet, file *ast.File) []string {
	var sites []string
	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		if s, err := strconv.Unquote(lit.Value); err == nil && membershipDeletes.MatchString(s) {
			sites = append(sites, fset.Position(lit.Pos()).String())
		}
		return true
	})
	return sites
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
			sites := membershipDeleteSites(fset, file)
			abs, err := filepath.Abs(path)
			if err != nil {
				return err
			}
			if strings.HasSuffix(abs, string(filepath.Separator)+guardedRemoval) {
				guarded += len(sites)
				return nil
			}
			for _, site := range sites {
				t.Errorf("%s: deletes a membership outside (*Tx).RemoveMembership", site)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// The scan must see the guarded removal's own delete, or it proves nothing.
	if guarded != 1 {
		t.Fatalf("found %d deletes in %s, want the guarded removal's one", guarded, guardedRemoval)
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
