package lifecycle

import (
	"strings"
)

// Namespace prefixes every externally installed tool name, isolating
// self-evolved extensions from built-in tools.
//
// The separator is "__", not "/": a tool name is sent to the model provider,
// whose grammar admits only [a-zA-Z0-9_-] up to 64 characters. A slash makes
// the provider reject the entire request — every turn, naming the tool array
// rather than the extension — so one installation would take the whole
// conversation down. The double underscore keeps the qualified name parseable
// while staying inside that grammar.
//
// Namespace 为每个外部安装的工具名加前缀，把自进化扩展与内建工具隔开。
//
// 分隔符是 "__" 而非 "/"：工具名要发送给模型供应商，其文法只接受 [a-zA-Z0-9_-]
// 且不超过 64 字符。斜杠会让供应商拒绝整个请求——每一轮都失败，且报错指向工具数组
// 而非扩展——故装一个扩展就会使整个对话不可用。双下划线让限定名仍可解析，同时落在
// 该文法之内。
const Namespace = "ext__"

// toolSeparator joins an extension name to one of its tool names inside a
// qualified tool name. Same constraint as Namespace.
//
// toolSeparator 在限定工具名内连接扩展名与其某个工具名。约束同 Namespace。
const toolSeparator = "__"

// qualify puts a bare name under the Namespace, leaving a pre-qualified name
// untouched. It is the single source of the naming convention.
//
// qualify 把裸名放进 Namespace，已带前缀的名字保持原样。它是命名约定的
// 单一来源。
func qualify(name string) string {
	if strings.HasPrefix(name, Namespace) {
		return name
	}
	return Namespace + name
}

// QualifyName returns the canonical registry key for an extension name,
// applying the Namespace prefix exactly as Install/Remove do. It exists so
// callers (e.g. the evolve tools) can report the real key without duplicating
// the naming convention.
//
// QualifyName 返回扩展名的规范注册表键，其前缀处理与 Install/Remove 完全一致。
// 它存在是为了让调用方（如 evolve 工具）在不重复命名约定的前提下报告真实键。
func QualifyName(name string) string {
	return qualify(name)
}

// QualifyTool returns the qualified name of one tool of a (possibly
// multi-tool) extension: ext__<name>__<tool>. It is the single source of the
// multi-tool naming convention, shared by resolveCallables and any caller that
// needs to predict the name.
//
// QualifyTool 返回（可能多工具的）扩展中单个工具的限定名：
// ext__<name>__<tool>。它是多工具命名约定的单一来源，被 resolveCallables 与任何需要
// 预测名字的调用方共享。
func QualifyTool(extName, tool string) string {
	return qualify(extName) + toolSeparator + tool
}
