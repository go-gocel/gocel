// Package read provides the file-reading tool: exact text (raw), line ranges
// (offset/limit), individual symbol bodies, a skeleton view of large files,
// and image attachments, with line-number gutters by default and binary
// detection.
//
// Reference: pi's built-in read (core/tools/read.js) is the parity baseline
// for the parts that serve the model best — image attachments, a bounded view
// with an explicit continuation offset, and strip-at-source path handling
// (the resolver drops the "@" mention prefix). gocel keeps what pi lacks and
// an agent benefits from: symbol-body extraction, the skeleton view of large
// files, raw=true as the edit hand-off, and a version fingerprint that makes
// read-before-edit enforceable.
//
// 包 read 提供文件读取工具：精确文本（raw）、行区间（offset/limit）、单个符号体、
// 大文件骨架视图，以及图片附件；默认带行号栏，并检测二进制文件。
//
// 参考：pi 的内置 read（core/tools/read.js）是"更适合模型"部分的对照基线——
// 图片附件、带显式续读 offset 的有界视图、在源头处理路径（解析器去掉 "@" 提及
// 前缀）。gocel 保留 pi 没有、而对 agent 有价值的能力：符号体提取、大文件骨架
// 视图、作为编辑交接的 raw=true，以及让 read-before-edit 可强制执行的版本指纹。
package read
