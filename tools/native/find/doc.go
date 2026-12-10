// Package find implements the find tool: locate files by glob pattern.
//
// The tool exists for one job — given a glob pattern and an optional base
// directory, return the matching file paths an agent can feed straight into
// read/edit. It follows the conventions coding agents expect: "**" recurses
// across directories, results are ordered newest-first by modification time,
// and .gitignore noise is filtered unless the caller opts out.
//
// Reference: pi ships the same capability as its built-in find tool
// (core/tools/find.js, backed by fd): pattern + path + limit, .gitignore
// respected, relative result paths. gocel keeps three LLM-facing strengths
// pi's find does not have — newest-first ordering (recently touched files are
// the likely target), deterministic ordering across filesystems, and live
// progress frames during a large walk — while aligning the input surface on
// pattern/path/limit.
//
// Package find 实现 find 工具：按文件名模式定位文件。
//
// 该工具只做一件事——给定 glob 模式与可选基准目录，返回可直接交给
// read/edit 的文件路径。行为遵循编码 agent 的通行约定："**" 跨目录递归，
// 结果按修改时间由新到旧排序，默认过滤 .gitignore 噪声（除非调用方显式关闭）。
//
// 参考：pi 以内置 find 工具提供同一能力（core/tools/find.js，底层 fd）：
// pattern + path + limit、尊重 .gitignore、返回相对路径。gocel 保留三项 pi 的
// find 没有的、面向大模型的优势——新到旧排序（最近改动的文件通常才是目标）、
// 跨文件系统确定性的顺序、大目录遍历期间的实时进度帧——同时把输入面对齐到
// pattern/path/limit。
package find
