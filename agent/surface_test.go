package agent_test

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

// moduleRoot is the import path prefix every package in this module shares.
const moduleRoot = "github.com/go-gocel/gocel/"

// publicPackages lists the packages a consumer may import. Everything else
// lives under internal/.
var publicPackages = []string{
	"model", "channel", "admission", "workspace",
	"event", "conversation", "result", "extension", "hitl", "window",
	"agent",
}

// TestPublicSignaturesNameNoInternalType is the architecture rule, enforced:
// a type under internal/ may not appear in the type of any exported symbol
// of a public package — not as a parameter, a result, a struct field, an
// interface method, or an element of a composite. The Go compiler refuses a
// consumer that imports internal/; this test refuses the leak one step
// earlier, inside the module, where it is still cheap to fix.
//
// 公开签名不得出现 internal 类型：internal/ 下的类型不得出现在公开包任何导出符号的
// 类型中——不是参数、结果、结构体字段、接口方法，也不是复合类型的元素。Go 编译器
// 拒绝 import internal/ 的消费者；本测试提前一步在模块内部拒绝泄漏，此时修复还便宜。
func TestPublicSignaturesNameNoInternalType(t *testing.T) {
	root := moduleRootDir(t)
	for _, name := range publicPackages {
		pkg := loadPackage(t, root, name)
		scope := pkg.Scope()
		for _, sym := range scope.Names() {
			obj := scope.Lookup(sym)
			if !obj.Exported() {
				continue
			}
			typ := obj.Type()
			if leaked := findInternalType(typ, map[types.Type]bool{}); leaked != "" {
				t.Errorf("%s.%s names an internal type:\n\t%s\n\t%s",
					pkg.Path(), obj.Name(), types.TypeString(typ, qualifier), leaked)
			}
			// Methods are not in the package scope, but their signatures are
			// part of the public surface this test guards. A *Window could
			// otherwise return an internal type from an exported method and
			// the check above would never see it.
			//
			// 方法不在包作用域中，但它们的签名也是本测试守护的公开面的一部分。
			// 否则 *Window 可以从导出方法返回 internal 类型而上面的检查永不察觉。
			named, ok := typ.(*types.Named)
			if !ok {
				continue
			}
			for i := 0; i < named.NumMethods(); i++ {
				m := named.Method(i)
				if !m.Exported() {
					continue
				}
				if leaked := findInternalType(m.Type(), map[types.Type]bool{}); leaked != "" {
					t.Errorf("%s.%s.%s names an internal type:\n\t%s\n\t%s",
						pkg.Path(), obj.Name(), m.Name(), types.TypeString(m.Type(), qualifier), leaked)
				}
			}
		}
	}
}

// TestPublicPackagesImportNoInternalPackage: the direct import list is a
// coarse first check — a dot-import or a blank import could otherwise slip
// past the type walk. agent is the one exception: it is the assembly root
// and must reach the implementations; its exported signatures are still
// checked by the test above.
//
// 公开包不得直接 import internal 包：这是粗粒度的前置检查——dot-import 或空导入
// 可能绕过类型遍历。agent 是唯一例外：它是装配根，必须触碰实现；它的导出签名仍由
// 上一个测试检查。
func TestPublicPackagesImportNoInternalPackage(t *testing.T) {
	root := moduleRootDir(t)
	for _, name := range publicPackages {
		if name == "agent" {
			continue
		}
		err := filepath.WalkDir(filepath.Join(root, name), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return err
			}
			f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, imp := range f.Imports {
				ip := strings.Trim(imp.Path.Value, `"`)
				if strings.Contains(ip, "/internal/") {
					t.Errorf("%s imports %s", strings.TrimPrefix(p, root+"/"), ip)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// TestWithLoggerIsTheOnlyLoggerEntry enforces the single-entry contract:
// agent.WithLogger is the only way to configure core logging. No other
// exported WithLogger/WithLogLevel/SetLogger symbol exists, and no public
// config struct exposes a Logger field.
//
// TestWithLoggerIsTheOnlyLoggerEntry 强制唯一入口契约：agent.WithLogger 是配置核心
// 日志的唯一方式。不存在其他导出的 WithLogger/WithLogLevel/SetLogger 符号，公开配置
// 结构体也不暴露 Logger 字段。
func TestWithLoggerIsTheOnlyLoggerEntry(t *testing.T) {
	root := moduleRootDir(t)
	publicDirs := make(map[string]bool, len(publicPackages))
	for _, name := range publicPackages {
		publicDirs[name] = true
	}
	withLoggerCount := 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") && p != root {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return err
		}
		pkgName := f.Name.Name
		rel := strings.TrimPrefix(p, root+"/")
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncDecl:
				if x.Recv != nil && x.Name.Name == "SetLogger" {
					t.Errorf("%s:%d: exported SetLogger method is a second logger entry", rel, fset.Position(x.Pos()).Line)
				}
				if x.Recv == nil && x.Name.Name == "WithLogger" {
					if pkgName != "agent" {
						t.Errorf("%s:%d: WithLogger outside agent is a second logger entry", rel, fset.Position(x.Pos()).Line)
					} else {
						withLoggerCount++
					}
				}
				if x.Recv == nil && x.Name.Name == "WithLogLevel" {
					t.Errorf("%s:%d: WithLogLevel is a forbidden second logger entry", rel, fset.Position(x.Pos()).Line)
				}
			case *ast.TypeSpec:
				if !x.Name.IsExported() {
					return true
				}
				st, ok := x.Type.(*ast.StructType)
				if !ok || !publicDirs[path.Base(filepath.Dir(p))] {
					return true
				}
				for _, field := range st.Fields.List {
					for _, name := range field.Names {
						if name.Name == "Logger" {
							t.Errorf("%s:%d: public struct %s exposes Logger field", rel, fset.Position(name.Pos()).Line, x.Name.Name)
						}
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if withLoggerCount != 1 {
		t.Fatalf("found %d agent.WithLogger definitions, want exactly 1", withLoggerCount)
	}
}

// ── helpers ───────────────────────────────────────────────────────────────

// findInternalType walks typ recursively and returns a description of the
// first type whose package path contains "/internal/", or "".
func findInternalType(typ types.Type, seen map[types.Type]bool) string {
	if typ == nil || seen[typ] {
		return ""
	}
	seen[typ] = true
	if named, ok := typ.(*types.Named); ok {
		if obj := named.Obj(); obj != nil && obj.Pkg() != nil && strings.Contains(obj.Pkg().Path(), "/internal/") {
			return "internal type " + obj.Pkg().Path() + "." + obj.Name()
		}
	}
	switch u := typ.Underlying().(type) {
	case *types.Struct:
		// An unexported struct reached through an exported symbol (a
		// func(*shellConfig) option) is part of that symbol's type; its
		// fields are walked. Only fields of exported struct types that are
		// themselves unexported are skipped — a consumer never sees them.
		//
		// 经导出符号到达的未导出结构体（如 func(*shellConfig) 选项）属于该符号的类型，
		// 其字段要遍历。只跳过导出结构体类型自身的未导出字段——消费者永远看不见它们。
		named, isNamed := typ.(*types.Named)
		skipUnexported := isNamed && named.Obj().Exported()
		for i := 0; i < u.NumFields(); i++ {
			if skipUnexported && !u.Field(i).Exported() {
				continue
			}
			if s := findInternalType(u.Field(i).Type(), seen); s != "" {
				return "field " + u.Field(i).Name() + " -> " + s
			}
		}
	case *types.Interface:
		for i := 0; i < u.NumMethods(); i++ {
			m := u.Method(i)
			if !m.Exported() {
				continue
			}
			if s := findInternalType(m.Type(), seen); s != "" {
				return "method " + m.Name() + " -> " + s
			}
		}
	case *types.Signature:
		if s := findInternalTypeTuple(u.Params(), seen); s != "" {
			return "parameter -> " + s
		}
		if s := findInternalTypeTuple(u.Results(), seen); s != "" {
			return "result -> " + s
		}
	case *types.Map:
		if s := findInternalType(u.Key(), seen); s != "" {
			return "map key -> " + s
		}
		return findInternalType(u.Elem(), seen)
	case *types.Slice:
		return findInternalType(u.Elem(), seen)
	case *types.Array:
		return findInternalType(u.Elem(), seen)
	case *types.Pointer:
		return findInternalType(u.Elem(), seen)
	case *types.Chan:
		return findInternalType(u.Elem(), seen)
	}
	return ""
}

func findInternalTypeTuple(tuple *types.Tuple, seen map[types.Type]bool) string {
	for i := 0; i < tuple.Len(); i++ {
		if s := findInternalType(tuple.At(i).Type(), seen); s != "" {
			return s
		}
	}
	return ""
}

// qualifier prints a type's package as its last path segment, which is how a
// consumer reads it.
func qualifier(pkg *types.Package) string {
	if pkg == nil {
		return ""
	}
	return path.Base(pkg.Path())
}

// loadPackage type-checks one public package from source, excluding tests.
func loadPackage(t *testing.T, root, name string) *types.Package {
	t.Helper()
	dir := filepath.Join(root, name)
	fset := token.NewFileSet()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	conf := &types.Config{Importer: importer.ForCompiler(fset, "source", nil), Error: func(error) {}}
	pkg, err := conf.Check(moduleRoot+name, fset, files, nil)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return pkg
}

// moduleRootDir finds the directory holding go.mod, starting from the test's
// working directory.
func moduleRootDir(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}
