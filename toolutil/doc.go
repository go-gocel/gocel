// Package toolutil holds stateless helpers shared by the bundled tools:
// atomic file writes, file permissions, binary/text detection, glob matching,
// workspace path resolution, .gitignore matching and version checks.
//
// Layer: L4 (extension). Used by ext/native/* only.
//
// Open surface: WriteFileAtomic, FilePerm, DefaultPerm, IsTextFile,
// IsBinaryFile, IsTextExt, TypeExts, GlobMatch, FileVersion, CheckVersion,
// StaleVersionError, IsStaleVersion, FormatResult, IOWorkers, IsSkippedDir,
// HideWindow, ToolResult, Gitignore with ParseGitignore and LoadGitignore.
//
// May depend on: the standard library only.
//
// Must not: import any gocel package — in particular not runtime/contract.
// ResolvePath, which needs a RunContext, lives in ext instead.
//
// Status: implemented. Moved here from the retired utils package; the
// package is now a leaf and no longer couples tool helpers to the kernel.
//
// 包 toolutil 持有内置工具共享的无状态辅助：原子写文件、文件权限、二进制/文本
// 判定、glob 匹配、工作区路径解析、.gitignore 匹配与版本检查。
//
// 层：L4（扩展），仅供 ext/native/* 使用。
//
// 开放能力：WriteFileAtomic、FilePerm、DefaultPerm、IsTextFile、
// IsBinaryFile、IsTextExt、TypeExts、GlobMatch、FileVersion、CheckVersion、
// StaleVersionError、IsStaleVersion、FormatResult、IOWorkers、IsSkippedDir、
// HideWindow、ToolResult、Gitignore 及 ParseGitignore、LoadGitignore。
//
// 允许依赖：仅标准库。
//
// 禁止：import 任何 gocel 包，尤其是 runtime/contract。需要 RunContext 的
// ResolvePath 已移入 ext。
//
// 状态：已实现。已自退役的 utils 包迁入；本包现为叶子，工具辅助不再耦合内核。
package toolutil
