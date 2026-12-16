// Package admission 回答一个问题：这一次调用允不允许发生。
//
// 它是权限词汇的唯一拥有者：调用想做什么（Effect）、碰的是什么（Resource/Scope）、
// 谁裁决（Policy）、裁成了什么（Decision/DecisionInfo）。本包只做判断，不做执行：
// 没有I/O、不阻塞、不持有状态，同一个请求永远得到同一个裁决。
//
// # 在项目中的位置
//
// 叶子模块：只依赖标准库。tools 用 Effect 声明副作用；loop/exec 在每次工具调用前
// 拿本包的 Policy 做裁决（Admit 在 loop/exec，不在这里——强制是内核的事，判断才是
// 本包的事）；event 的裁决帧携带本包的 DecisionInfo；agent 把宿主的策略装进运行。
//
// # 提供的功能
//
// 一、裁决的输入与输出
//
//	Request         一次调用的请求：Effect（想做什么）+ Resource（碰什么）+ Tool/Args
//	Resource        调用所触达的对象，接口只有一个方法 InScope(Scope) bool
//	Path             文件系统资源（工作区内的相对路径）
//	Hostname         网络资源（不带 scheme 与端口的主机名）
//	NoResource       调用不触达任何具名资源（总是落在任何 Scope 内）
//	Unresolved       工具无法指明目标（永远不落在任何 Scope 内，因此 fail-closed）
//
// 裁决的两层次序：策略只裁判「已解析」的作用。资源解析失败（如路径逃逸工作
// 区根）在任何 Policy.Decide 之前即以 Unresolved fail-closed 拒绝，理由中携带解
// 析器的底层错误。这意味着 Scope 规则只约束工作区内可解析的资源——越界路径由解
// 析层拦截，永不到达策略层。
//	Scope            资源的范围：一组 Path 与一组 Hostname
//	  .Contains(r)   资源 r 是否落在范围内
//	  .Intersect(o)  两个范围的交集（交集为空 = 什么都碰不到）
//	Decision         裁决结果：Kind（Allow / Ask / Deny）+ Reason
//	DecisionKind     裁决的种类：Allow 放行；Ask 先问人再放行；Deny 拒绝
//	DecisionInfo     裁决在事件流上的载荷：谁、在哪一步、对哪个工具、裁了什么、为什么
//
// 二、副作用
//
//	Effect           工具调用的副作用类别：Read / Write / Exec / Network / UserData / Evolve
//	EffectSet        Effect 的集合（位集），是"哪些副作用"的唯一表示
//	  NewEffectSet   由若干 Effect 构造集合
//	  AllEffects     全部副作用
//	  Has / ContainsAll / Intersect / Union / Effects / String   集合运算
//	ParseEffect     由规范名字解析 Effect（配置文件、模块 ABI 用）
//
// 三、策略
//
//	Policy           策略接口：Decide(Request) Decision。纯函数，无 I/O
//	PolicyFunc       把函数适配成 Policy
//	Intersect        多个策略取交集：任何一个 Deny 即拒绝，任何一个 Ask 即需问人
//	Provided         由"已提供的副作用集合"生成的策略：集合之外一律 Deny
//	Explainer        可选能力：策略用一句话说明自己放行什么（渲染给模型看）
//
// 四、内置策略
//
//	AllowAll         放行一切
//	DenyAll          拒绝一切
//	ReadOnly         只放行 EffectRead
//	Within           只放行落在给定 Scope 内的请求
//	Rules            规则表：按序首条匹配生效，每条 = Effect + Scope + Decision
//
// 五、序列化
//
//	Request 实现了 MarshalJSON / UnmarshalJSON，Resource 以带类型标记的形式编解码，
//	使请求可以跨进程（模块 ABI、日志、审计）往返而不丢失资源类型。
//
// # 怎么用
//
// 宿主：实现 Policy（或直接选一个内置策略），在装配时交给 agent。工具：在自己的
// ToolMeta 里声明 Effect，不自行判断是否放行。需要人工审批的策略返回 Ask，由内核
// 停下来等人（见 input 包）。
//
// 本包不做的事：不执行调用、不发布事件、不等待人工输入、不读取配置——这些分别属于
// loop/exec、event、input 与 agent。
package admission
