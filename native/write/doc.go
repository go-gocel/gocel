// Package write provides the file-writing tool: full-file writes with
// version guarding, optional backup, create-if-absent, atomic replacement and
// per-path serialization.
//
// Reference: pi's built-in write (core/tools/write.js) is the parity baseline
// for the basic contract — create parent directories, overwrite in place, and
// serialize per-path mutations (withFileMutationQueue). gocel keeps its
// stronger guarantees on top: atomic write, preserved file mode, version
// fingerprint, backup and create_if_absent.
//
// 包 write 提供文件写入工具：带版本守卫的整文件写入，可选备份、仅新建、原子
// 替换与按路径串行化。
//
// 参考：pi 的内置 write（core/tools/write.js）是基本契约的对照基线——自动创建
// 父目录、原地覆盖、按路径串行化变更（withFileMutationQueue）。gocel 在其上保留
// 更强保证：原子写、保留文件模式、版本指纹、备份与 create_if_absent。
package write
