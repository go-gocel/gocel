// Package edit provides the surgical file-editing tool: exact string
// replacement (single or batch), CRLF fallback, and read-before-edit version
// guarding.
//
// Reference: pi's built-in edit (core/tools/edit.js) is the parity baseline
// for the batch contract — edits[] matched against the original content,
// uniqueness and non-overlap required, and line-ending normalization so a
// model that emits "\n" can still edit a CRLF file. gocel keeps what pi does
// not have: the version fingerprint (expect_version), replace_all, the
// single-edit form, and an atomic write.
//
// 包 edit 提供外科式文件编辑工具：精确字符串替换（单个或批量）、CRLF 回退，
// 以及 read-before-edit 版本守卫。
//
// 参考：pi 的内置 edit（core/tools/edit.js）是批量契约的对照基线——edits[] 匹配
// 原始内容、要求唯一且不重叠、行尾归一使只输出 "\n" 的模型也能编辑 CRLF 文件。
// gocel 保留 pi 没有的能力：版本指纹（expect_version）、replace_all、单编辑
// 形式与原子写。
package edit
