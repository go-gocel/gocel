package agent_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// assemblySymbols are what an implementation under internal/ may never
// name. The contracts (Extension, InputResolver, …) live in their own public
// packages; agent adds only the assembly, and an implementation that reached
// for it would depend on the thing that depends on it.
//
// internal 下的实现永远不得引用的符号：契约在各自的公开包，agent 只增加装配；实现
// 若伸手拿装配，就会依赖依赖它的东西。
var assemblySymbols = map[string]bool{
	"New": true, "Agent": true, "Option": true,
	"WithName": true, "WithModel": true, "WithExtension": true, "WithWorkspace": true,
	"WithPolicy": true, "WithSystemPrompt": true, "WithMaxSteps": true,
	"WithEnvironment": true, "WithInputResolver": true,
	"OpenAI": true, "Anthropic": true, "Gemini": true, "FileSystem": true, "Shell": true,
}

// TestInternalNeverNamesAssemblySymbols: a file under internal/ may import
// agent for a contract type, but every selector on that import must name a
// contract, never a symbol from the assembly surface.
//
// internal 不得引用 agent 的装配符号：internal/ 下的文件可以为契约类型 import
// agent，但对该 import 的每个选择器必须命名契约，绝不命名装配面的符号。
func TestInternalNeverNamesAssemblySymbols(t *testing.T) {
	root := moduleRootDir(t)
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
			return err
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return err
		}
		// The local name the file uses for the agent package ("agent" or an
		// alias); empty when the file does not import it.
		agentName := ""
		for _, imp := range f.Imports {
			if strings.Trim(imp.Path.Value, `"`) == moduleRoot+"agent" {
				agentName = "agent"
				if imp.Name != nil {
					agentName = imp.Name.Name
				}
			}
		}
		if agentName == "" {
			return nil
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == agentName && assemblySymbols[sel.Sel.Name] {
				t.Errorf("%s:%d: internal names agent.%s — the assembly surface is not for implementations",
					strings.TrimPrefix(p, root+"/"), fset.Position(sel.Pos()).Line, sel.Sel.Name)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
