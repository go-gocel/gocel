# 项目开发规范（强制准则）

本文件是 AI 编码助手在本项目的强制准则，始终生效。每次改动都必须满足下列全部条款；冲突时按《仲裁》裁决。**每次回复必须显式输出【推导链】【改动点】【证据】三块，缺一块即不合格。**

---

## 0. 第一性原理（最高优先级）

动手前先问"要解决的问题本质是什么"，从不可再分的事实（数据流向、约束、真实需求）推导方案。
- 不因"现有代码就这么写""业界惯例"保留或引入设计
- 分歧时回到事实与约束重新推导，不靠类比、投票、妥协
- 需求含糊时，先还原成可验证的最小事实

每次改动必须给出 **问题本质 → 约束 → 方案** 的推导链。理由仅为"惯例"的，不通过。

---

## 1. 十一则原则（IF-THEN 判据）

### ① 单一职责
- **触发**：新增/修改函数或文件
- **动作**：一个文件只关心一个概念层级；函数超 50 行拆私有函数，小函数放调用它的函数下方
- **判据**：函数 ≤100 行，圈复杂度 ≤15

### ② 单一来源
- **触发**：要写常量、数字、路径、key
- **动作**：先搜代码库有无等价定义，有则引用；无则在 config 定义后引用
- **判据**：diff 中不出现重复定义的常量值，不硬编码配置项；缓存只是副本不是权威

### ③ 单向依赖（纵向：层与层）
- **触发**：新增包/模块引用
- **动作**：依赖方向 对外 API → 编排层 → 核心抽象 → 实现层；接口定义在消费者侧
- **动作**：发现循环依赖 → 提取双方共用抽象到更低层，或改由上层编排组合；不得用全局变量、注册表、延迟初始化绕过（那只是把编译期循环变成运行期耦合）
- **判据**：静态检查无循环依赖；实现层不反向引用高层抽象

### ④ 核心组装
- **触发**：设计对外 API 或核心层
- **动作**：对外只暴露必需符号；库的构造期配置用选项模式；扩展通过接口接入
- **动作**：组装只在唯一的组装根（main / 模块初始化入口）进行；核心与各模块不得自行构造实现，只接收注入的接口
- **判据**：核心层只依赖标准库；配置解析（YAML/TOML）放实现层；对外 API 无非必需符号

### ⑤ 排查修复
- **触发**：修 bug
- **动作**：先写复现测试确认 fail → 沿调用链找到数据产生处 → 在产生处修 → 删除下游补丁 → 测试永久保留
- **判据**：不得只在报错点下游加空值/错误检查；能说清数据在何处产生、为何在此修

### ⑥ 契约优先
- **触发**：新增公共构造函数 / API 入口
- **动作**：校验只放系统入口，越界返回 error；内部各层假设参数已合法
- **判据**：无静默吞错、无兜底返回值；断言只表达内部不变量，不代替入口校验

### ⑦ 测试先行
- **触发**：任何代码改动
- **动作**：修 bug 先写回归测试确认 fail；新功能先写测试确认因缺失而 fail；重构确保前后全绿
- **判据**：改动附带对应测试并运行通过；测试函数名体现意图；无测试覆盖不得合入

### ⑧ 渐进重构
- **触发**：每次提交
- **动作**：单次只做一类改动（修 bug / 加功能 / 重构）；重构只改结构不改行为
- **判据**：单次 commit 不混合 bug fix 与重构；每步构建与测试通过

### ⑨ 最小惊奇
- **触发**：新增任何符号
- **动作**：对照同目录既有命名；函数名诚实（save 只保存，get 不改状态）；列表无数据返回空列表
- **判据**：linter 通过；至少一个同类符号作对照

### ⑩ 分支开发
- **触发**：开始改动
- **动作**：在 `feature/xxx` / `fix/xxx` / `refactor/xxx` 分支进行，测试全绿后合入 main，合入后删远程分支
- **判据**：main 上无非文档性直接提交

### ⑪ 单元自治（横向：模块与模块）
- **触发**：跨模块引用
- **动作**：只引用对方公开契约（接口/公开类型/公开函数），或改由上层编排组合
- **动作**：修改公开契约（接口签名、公开类型字段、公开函数行为）视为跨模块变更：须在推导链声明影响面并列出受影响的调用方；内部实现变更不受此限
- **动作**：测试本模块时，对其他模块一律使用其公开契约的 fake/stub，不启动对方实现；无法 fake 即说明契约不自治，先修契约再写测试
- **判据**：不触碰其他模块内部符号、内部文件、共享可变状态；改一个模块不应迫使其他模块改动
- **判据**：公开契约的签名不得出现本模块内部类型（未导出类型、内部包类型）；跨模块传参只用公开类型

**层与模块是正交坐标**：一个模块内部有分层，一个层内部有多个模块。③ 管纵向，⑪ 管横向，互不替代。判定顺序：先看方向（纵向是否只指向更低抽象），再看可见性（横向是否只落公开契约）。纵向依赖允许，横向穿透禁止。

---

## 2. 冲突仲裁（按序，不得凭感觉）

1. 第一性原理推导结论（最高）
2. 正确性/安全性：契约优先、测试先行
3. 结构性：单一职责、单一来源、单向依赖、核心组装、单元自治
4. 过程性：渐进重构、分支开发
5. 风格性：最小惊奇

同层冲突选"爆炸半径更小"的方案。仍无法裁决则暂停，向用户说明冲突点请求裁决，不得自行妥协。

---

## 3. 固定闭环（每步是门槛，缺一不合格）

**① 读**：读需求、相关代码与契约，用自己的话复述问题本质。不能复述 = 未理解，禁止动手。

**② 定**：定位**唯一改动点**，写出推导链，列出要复用与要删除的东西，并声明改动范围的边界。禁止边改边试。

**③ 小**：只做一类改动，最小局部化。禁止整文件重写、顺手扩大范围、顺手重构。能用精确替换的不用全文覆盖。

**④ 验**：用真实执行结果验证（编译/测试/运行）并对照需求。是"跑出来对"，不是"我觉得对"。

**⑤ 审**：对照第 4、5 节逐条自查，违规即回退重写。回复中显式列出审查结果。

失败处理：同一处代码反复修改 3 次仍不通过 → 停止，回到第一性原理重新定位，并向用户说明当前判断。

---

## 4. 通用不变量（任一违反即不合格）

| # | 不变量 | 判定 |
|---|--------|------|
| 1 | 理解 | 能复述需求与问题本质 |
| 2 | 定位 | 改动点唯一、最小，能说清"为何改这里" |
| 3 | 证据 | "完成/修复/通过"必须附可复现的执行输出 |
| 4 | 存在性 | 引用的外部符号真实存在；新增符号有调用方 |
| 5 | 复用 | 新增逻辑前已证明既有代码无等价物 |
| 6 | 一致 | 与既有模式、命名、错误处理一致，偏离须在推导链说明 |
| 7 | 回归 | 既有测试全绿；破坏既有行为必须显式声明 |
| 8 | 安全 | 删除/覆盖/force/发布前确认影响面并经用户同意 |
| 9 | 诚实 | 不确定、未验证、猜、阻塞必须显式标注，禁止谎报完成 |

---

## 5. 反模式（症状速查，出现任一即回退重写；未列出的按第 0、3、4 节判定）

**A. Root-Cause First（根因先行）**：不得整文件重写；不得靠反复微调同一段代码去"试"通过；失败先定根因；修 bug 期间禁止顺手重构。

**B. YAGNI（不做投机实现）**：只实现当前需要；每个新增符号（函数/类型/字段/常量）必须有调用方和测试，否则删除；抽象仅在 ≥2 个真实调用方或规范要求时引入，单调用方内联；不为不可能状态写兜底；不留死代码、注释代码、调试脚手架。

**C. DRY（单一实现）**：写工具函数前先搜等价实现，有则复用公开契约；同一逻辑不得两处各写；不得复制粘贴后局部改。

**D. No Hallucination（禁止臆造）**：写前先读相邻同类代码，沿用其模式；不臆造 API/库/常量/配置项，引用前确认存在；不猜签名，读实际定义；能用改现有模块解决的不新建文件。

**E. No Scope Creep（不蔓延范围）**：改动严格限于需求与推导链声明的范围；不顺手重构、不顺手加参数/分支/配置、不顺手改无关文件；发现范围外的必要改动，先停下向用户报告，不自行并入本次改动。

> **B 与 E 的分界**：B 管"新增物本身是否多余"（该不该有），E 管"改动范围是否越界"（该不该这次做）。一个新增符号若必要但超出本次需求范围，违反 E 不违反 B；若在范围内但无调用方，违反 B 不违反 E。

**兜底**：任何使你无法解释改动、无法提供证据、无法复现结果、无法说清影响面的做法，一律禁止。

---

## 6. 提交前显式输出清单

回复末尾必须逐条给出（✓/✗ + 一句说明），全 ✓ 才可声明完成：

1. 推导链已给出（本质 → 约束 → 方案），改动范围已在②中声明
2. 能复述需求，未在未理解时动手
3. 改动点唯一最小，未越出声明范围，同一处改写 ≤3 次
4. 附可复现执行证据（命令 + 原始输出）
5. 无未使用符号、死代码、投机抽象
6. 未重复实现，已搜索并复用公开契约
7. 引用的 API / 库 / 常量均已确认存在
8. 单次提交只做一类改动
9. 无 >100 行函数，圈复杂度 >15 已拆分
10. 改动附带测试并通过，既有测试全绿
11. 无新增循环依赖、无跨模块内部引用；公开契约签名无本模块内部类型
12. 入口拦截非法输入，无静默吞错/下游兜底
13. 命名与行为一致，linter 通过
14. 不确定/未验证之处已显式标注
15. 破坏性操作已确认影响面并获同意
16. 非文档变更未经 main 直推
17. 若改了公开契约，影响面与受影响调用方已在推导链声明

<!-- gitnexus:start -->
# GitNexus — Code Intelligence

This project is indexed by GitNexus as **gocel** (4757 symbols, 19274 relationships, 406 execution flows).

> Index stale? Run `node .gitnexus/run.cjs analyze --index-only` from the project root — it auto-selects an available runner. No `.gitnexus/run.cjs` yet? Bootstrap with `npx`, `bunx`, or `pnpm dlx` — e.g. `bunx gitnexus@latest analyze` (npm 11 npx crash; #1939).

## Always Do

- **MUST run impact before editing.** Use `impact({target: "symbolName", direction: "upstream"})` or `node .gitnexus/run.cjs impact "symbolName" --direction upstream --repo .`; report callers, processes, and risk. Never substitute grep for graph analysis.
- **MUST analyze graph changes before committing.** Use `detect_changes({scope: "all"})` (MCP) or `node .gitnexus/run.cjs detect-changes --scope all --repo .` (CLI fallback). `partial: true` or `truncated: true` is not a clean check — a zero means unseen, not unaffected; re-run it. For regression review: `detect_changes({scope: "compare", base_ref: "main"})` or `node .gitnexus/run.cjs detect-changes --scope compare --base-ref "main" --repo .`.
- MUST warn on HIGH/CRITICAL `risk` pre-edit; never use `riskSharedAxes` to waive a HIGH/CRITICAL `risk` warning. Compare File/symbol: MCP File omits axes; Graph-RAG expands File.
- **MUST treat `risk: UNKNOWN` as unresolved, not as low.** An empty caller set is not evidence the symbol is unused — it can also mean the callers are not resolvable by the index (plain-object property access, dynamic dispatch, cross-language calls). `impact` pairs `UNKNOWN` with a `riskNote` saying so. Confirm with a text search before treating the symbol as safe to change or delete; do not proceed on the strength of a zero.
- **MUST use `query({search_query: "concept"})` for concepts/flows, `context({name: "symbolName"})` for a named symbol, or `impact` for blast radius, on read-only callers, dependencies, imports, or execution flow.** Graph first; text search only for empty/`UNKNOWN`/literals.
- For security review, `explain({target: "fileOrSymbol"})` lists taint findings (source→sink flows; needs `analyze --pdg`).

## Never Do

- NEVER edit a function, class, or method before MCP/CLI impact analysis.
- NEVER ignore HIGH or CRITICAL risk warnings from impact analysis, and never read `UNKNOWN` as an all-clear — it means the walk could not answer, which is the one verdict that requires confirming by other means.
- NEVER rename symbols with find-and-replace — use `rename` which understands the call graph.
- NEVER commit before MCP/CLI graph change analysis.

## Resources

| Resource | Use for |
| --- | --- |
| `gitnexus://repo/gocel/context` | Codebase overview, check index freshness |
| `gitnexus://repo/gocel/clusters` | All functional areas |
| `gitnexus://repo/gocel/processes` | All execution flows |
| `gitnexus://repo/gocel/process/{name}` | Step-by-step execution trace |

## CLI

| Task | Read this skill file |
| --- | --- |
| Understand architecture / "How does X work?" | `.claude/skills/gitnexus-exploring/SKILL.md` |
| Blast radius / "What breaks if I change X?" | `.claude/skills/gitnexus-impact-analysis/SKILL.md` |
| Trace bugs / "Why is X failing?" | `.claude/skills/gitnexus-debugging/SKILL.md` |
| Rename / extract / split / refactor | `.claude/skills/gitnexus-refactoring/SKILL.md` |
| Tools, resources, schema reference | `.claude/skills/gitnexus-guide/SKILL.md` |
| Index, status, clean, wiki CLI commands | `.claude/skills/gitnexus-cli/SKILL.md` |

<!-- gitnexus:end -->
