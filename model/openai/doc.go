// Package openai 是 OpenAI Chat Completions 方言的模型适配器，也适用于众多兼容服务。
//
// # 它是什么
//
// 把 model 的消息翻译成 Chat Completions 线协议，再把回复翻译回 model.Message。
//
// # 在项目中的位置
//
// model 能力面的子包。依赖 model 与 model/transport。
//
// # 开放的 API
//
//	Config（BaseURL、Model、APIKey、Headers、ContextWindow、…）   方言专有配置
//	New(Config) (model.ChatModel, error)                           构造；实现 ContextWindower
//	Provider                                                      方言名
//
// # 怎么用
//
// 客户 import 本方言后直接 New(Config{…})；方言间切换即换 import。
package openai
