package player

import (
	"go/ast"
	"go/parser"
	gotoken "go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"afloat/library"
)

type nothing struct{}

func (nothing) Import(path string) (*types.Package, error) {
	return types.NewPackage(path, filepath.Base(path)), nil
}

func playerTypes(t *testing.T) (*gotoken.FileSet, []*ast.File, *types.Info, *types.Package) {
	fset := gotoken.NewFileSet()
	var files []*ast.File
	names, _ := filepath.Glob("*.go")
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Types: map[ast.Expr]types.TypeAndValue{}}
	known := types.Config{Importer: nothing{}, Error: func(error) {}} // what other packages have doesn't matter here
	pkg, _ := known.Check("player", fset, files, info)

	return fset, files, info, pkg
}

// Every struct{ *Control; ... } is a feature of Control: a type in files of its
// own. What it knows is its own, and so are its methods: the others call those,
// or nudge it. By whatever name they get hold of it.
func TestFeaturesKeepToThemselves(t *testing.T) {
	fset, files, info, pkg := playerTypes(t)
	control := pkg.Scope().Lookup("Control").Type()
	file := func(o gotoken.Pos) string { return fset.Position(o).Filename }
	more := map[string][]string{ // what has more than the file its type is in
		"shelf":   {"addon.go"},
		"windows": {"lists.go", "import.go", "made.go"},
	}
	owner := map[types.Object]string{} // of each field
	in := map[string][]string{}
	kept := control.Underlying().(*types.Struct)
	for i := range kept.NumFields() {
		of, ok := kept.Field(i).Type().(*types.Named)
		if !ok || of.Obj().Pkg() != pkg {
			continue
		}
		s, ok := of.Underlying().(*types.Struct)
		if !ok || s.NumFields() == 0 || !s.Field(0).Embedded() || !types.Identical(s.Field(0).Type(), types.NewPointer(control)) {
			continue
		}
		name := of.Obj().Name()
		in[name] = append(more[name], file(of.Obj().Pos()))
		for f := range s.Fields() {
			if !f.Embedded() {
				owner[f] = name
			}
		}
	}
	if len(in) < 7 {
		t.Errorf("only %d features were found: %v", len(in), in)
	}
	for name := range more {
		if in[name] == nil {
			t.Errorf("%s isn't there any more: change this test with it", name)
		}
	}
	nudges := map[ast.Node]bool{} // x.wanted in x.wanted.now()
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if now, ok := n.Fun.(*ast.SelectorExpr); ok && now.Sel.Name == "now" {
					if of, ok := now.X.(*ast.SelectorExpr); ok {
						nudges[of.Sel] = true
					}
				}
			case *ast.FuncDecl:
				if n.Recv == nil {
					break
				}
				of := types.Unalias(info.Types[n.Recv.List[0].Type].Type)
				if p, ok := of.(*types.Pointer); ok {
					of = p.Elem()
				}
				if of, ok := of.(*types.Named); ok && in[of.Obj().Name()] != nil && !slices.Contains(in[of.Obj().Name()], file(n.Pos())) {
					t.Errorf("%s: %s is a method of %s", fset.Position(n.Pos()), n.Name.Name, of.Obj().Name())
				}
			case *ast.CompositeLit:
				if of, ok := info.Types[n].Type.(*types.Named); ok && of.Obj().Pkg() == pkg && in[of.Obj().Name()] != nil && !slices.Contains(in[of.Obj().Name()], file(n.Pos())) {
					t.Errorf("%s: another %s is made here", fset.Position(n.Pos()), of.Obj().Name())
				}
			case *ast.Ident:
				if name := owner[info.Uses[n]]; name != "" && !nudges[n] && !slices.Contains(in[name], file(n.Pos())) {
					t.Errorf("%s: %s belongs to %s", fset.Position(n.Pos()), n.Name, name)
				}
			}
			return true
		})
	}
}

// What follows from a change is done at the end of the turn, by nobody else.
func TestOnlyTheEndOfATurnSavesAndPrepares(t *testing.T) {
	may := map[string][]string{ // who calls it
		"store":    {"EndTurn", "Close", "saved", "LeaveSelf"}, // signing out waits for the disk, and before the loop runs there are no turns
		"prepare":  {"EndTurn"},
		"autoplay": {"EndTurn", "Tick"},
		"write":    {"store"},
		"save":     {"write"},
	}
	set, files, info, pkg := playerTypes(t)
	player := pkg.Scope().Lookup("Player").Type()
	seen := map[string]bool{}
	for _, parsed := range files {
		for _, d := range parsed.Decls {
			in, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			ast.Inspect(in, func(n ast.Node) bool {
				s, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				who, guarded := may[s.Sel.Name]
				if !guarded {
					return true
				}
				obj, _, _ := types.LookupFieldOrMethod(player, true, pkg, s.Sel.Name)
				if obj == nil || info.Uses[s.Sel] != obj {
					return true
				}
				seen[s.Sel.Name] = true
				for _, w := range who {
					if w == in.Name.Name {
						return true
					}
				}
				t.Errorf("%s: %s calls %s", set.Position(s.Pos()), in.Name.Name, s.Sel.Name)
				return true
			})
		}
	}
	if len(seen) != len(may) {
		t.Errorf("only %v are there", seen)
	}
}

// A music folder whose name isn't UTF-8 is still the same after a restart.
func TestMusicFolderOfAnyBytes(t *testing.T) {
	at(t, func(d *desk) {
		d.keeps(func(string) ([]library.Place, error) { return nil, nil })
		folder := filepath.Join(t.TempDir(), "M\xfcsik") // Latin-1, as on old drives
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Skip(err)
		}
		if said, err := d.music.choose(d.t.Context(), folder); err != nil {
			t.Fatal(said, err)
		}
		if d.set = d.settings(); d.music.folder() != folder {
			t.Errorf("chosen %q, saved %q", folder, d.settings().Folder)
		}
	})
}
