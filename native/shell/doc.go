// Package shell provides shell execution tools for gocel agents: a terminal
// provider (AllCallables) and the Terminal entry that runs a command in the
// configured work directory, with per-context shell selection.
//
// Reference: pi's built-in bash/powershell (core/tools/bash.js) is the parity
// baseline for the output contract — ANSI-free model text, the untruncated
// output spilled to a temp file and reported by path, a numeric exit code,
// and a timeout in seconds. gocel keeps its own strengths: a single
// cross-platform terminal tool with per-context shell resolution, a per-call
// working directory, a head+tail truncation view (the first error and the
// final status both matter), live progress frames, and a bounded default
// timeout. Terminal declares the exec effect explicitly instead of relying on
// the kernel's conservative {write, exec} fallback.
//
// 包 shell 为 gocel agent 提供 shell 执行工具：终端提供者（AllCallables）与在
// 配置工作目录中执行命令的 Terminal 入口，并支持按上下文选择 shell。
//
// 参考：pi 的内置 bash/powershell（core/tools/bash.js）是输出契约的对照基线——
// 无 ANSI 的模型文本、把未截断输出落盘并报告路径、数字退出码、以秒为单位的
// 超时。gocel 保留自身优势：单一跨平台 terminal 工具与按上下文解析 shell、
// 单次调用可设工作目录、头+尾截断视图（首个错误与最终状态都重要）、实时进度帧、
// 有界默认超时。Terminal 显式声明 exec 副作用，而不依赖内核保守的
// {write, exec} 回退。
package shell
