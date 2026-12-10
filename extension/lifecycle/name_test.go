package lifecycle

import (
	"regexp"
	"testing"
)

// TestQualifiedNamesAreUsableToolNames pins the constraint that made every
// installation invisible: the namespace separator has to survive the model
// provider's tool-name grammar. A name outside [a-zA-Z0-9_-] (max 64) is
// rejected by the provider for the whole request, so one installed extension
// made every turn fail — and the failure named the tool array, not the
// extension, so it read as a client bug rather than a naming choice.
//
// TestQualifiedNamesAreUsableToolNames 钉住「安装让一切不可见」的那个约束：命名空间
// 分隔符必须能通过模型供应商的工具名文法。[a-zA-Z0-9_-]（最长 64）之外的名字会让
// 供应商拒绝整个请求，故装上一个扩展就使每一轮都失败——而报错指向工具数组而非扩展，
// 读起来像客户端 bug，而不是一个命名选择。
func TestQualifiedNamesAreUsableToolNames(t *testing.T) {
	valid := regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
	for _, got := range []string{
		QualifyName("demo"),
		QualifyTool("demo", "echo"),
		QualifyTool("skills", "pdf-report"),
		QualifyTool("system_time", "invoke"),
	} {
		if !valid.MatchString(got) {
			t.Errorf("qualified name %q is not a usable tool name", got)
		}
	}
}

// TestQualifyIsIdempotent pins that qualifying an already-qualified name is a
// no-op, so a caller that predicts a key and one that installs it agree.
//
// TestQualifyIsIdempotent 钉住「对已限定名再限定是空操作」，使预测键的调用方与安装
// 它的调用方一致。
func TestQualifyIsIdempotent(t *testing.T) {
	once := QualifyName("demo")
	if twice := QualifyName(once); twice != once {
		t.Errorf("QualifyName(%q) = %q, want %q", once, twice, once)
	}
}
