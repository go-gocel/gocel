// Package transport 是模型适配器共用的 HTTP/SSE 传输：发请求、读流式响应、把网络与
// 状态码错误翻译成 model.ModelError。适配器看不到 HTTP 细节，只调这里。
//
// # 它是什么
//
// 提供方无关的传输层。
//
// # 在项目中的位置
//
// model 能力面的叶子子包。只依赖 model 与标准库。
//
// # 开放的 API
//
//	Transport / NewTransport(TransportConfig)   一个可复用的传输
//	Do                                        发一次请求，返回响应体
//	DoStream                                  发一次流式请求，返回可逐行读取的流
//	SSEScanner                                解析 SSE 流（拉取式）
//	TransportConfig                           超时、代理、鉴权头等
//
// # 怎么用
//
// 由各适配器构造使用；使用方不直接接触。
package transport
