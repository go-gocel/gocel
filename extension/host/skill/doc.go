// Package skill adapts a set of skill directories to the host-agnostic
// extension contract (ext/abi). It is a config-driven host: the "code blob"
// is a JSON description of the roots to scan, and each skill becomes its own
// first-class tool — the model calls the skill it wants directly, instead of a
// list/load dispatch tool.
//
//	{"dirs": ["/skills", "/team-skills"]}
//
// A skill is a directory containing a SKILL.md file with YAML front matter:
//
//	---
//	name: pdf-report
//	description: Generate structured PDF reports
//	---
//	<instructions injected into the conversation on load>
//
// Invoking a skill tool reads the manifest lazily and returns its instructions
// (plus a list of supporting files), so edits after install are visible on
// the next call. The set of skills is snapshotted at compile time — the tool
// names and descriptions must be known to the model up front; re-install the
// extension to refresh.
//
// 包 skill 把一组技能目录适配到宿主无关扩展契约（ext/abi）。它是配置驱动宿主：
// 「代码块」是待扫描根目录的 JSON 描述，每个技能成为自己的一个一级工具——模型
// 直接调用所需技能，而非走 list/load 分发工具。
//
//	{"dirs": ["/skills", "/team-skills"]}
//
// 技能 = 含 SKILL.md（YAML front matter：name / description）的目录。
//
// 调用技能工具惰性读取清单并返回其指引（外加支撑文件清单），因此安装后的修改在
// 下次调用可见。技能集合在编译时快照——工具名与描述必须提前为模型所知；刷新请
// 重新安装该扩展。
package skill
