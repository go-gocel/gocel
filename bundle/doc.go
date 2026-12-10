// Package bundle 是随附件：默认发货的东西——通用工具箱、随附的宿主、随附的模型
// 适配器。它回答"开箱能用什么"，不回答"怎么装配"。
//
// # 它是什么
//
// 产品决定的集合：默认工具、默认宿主目录、提供方工厂。
//
// # 在项目中的位置
//
// 顶层。依赖 tools/native/*、extension/host/*、model/*。被 agent（默认工具箱）与
// gocel 门面使用；不依赖它们。
//
// # 开放的 API
//
//	DefaultTools() []tools.Callable            read/write/edit/grep/find/shell 六个工具
//	DefaultShellTimeout                        shell 未声明超时时的默认上限
//	BundledHosts() *host.Registry              wasm/lua/jsonrpc/mcp/skill 五个宿主
//	NewModel(ModelSpec) (model.ChatModel, error) 按方言构造模型；ModelSpec 是方言无关的
//	                                           配置（ModelKind、BaseURL、Model、APIKey、
//	                                           Headers、ContextWindow）
//	ModelKind                                  ModelOpenAI / ModelAnthropic / ModelGemini
//	ErrUnknownModelKind                        方言未实现时 NewModel 返回
//
// # 怎么用
//
//	m, err := bundle.NewModel(bundle.ModelSpec{ModelKind: bundle.ModelOpenAI, ...})
//	a, err := agent.New(agent.WithModel(m))   // 不传 With 时默认装 DefaultTools()
package bundle
