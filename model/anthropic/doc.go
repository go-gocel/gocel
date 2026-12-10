// Package anthropic 是 Anthropic Messages 方言的模型适配器。
//
// # 它是什么
//
// 把 model 的消息翻译成 Anthropic 的线协议，再把回复翻译回 model.Message。
//
// # 在项目中的位置
//
// model 能力面的子包。依赖 model 与 model/transport。
//
// # 开放的 API
//
//	Config（BaseURL、Model、APIKey、Headers、ContextWindow、…）   方言专有配置
//	New(Config) (model.ChatModel, error)                           构造；实现 ContextWindower
//	Provider / DefaultVersion                                     方言名与默认 API 版本
//
// # 怎么用
//
// 一般经 bundle.NewModel 选方言；需要方言专有选项时直接 New(Config{…})。
package anthropic
