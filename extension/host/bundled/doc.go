// Package bundled registers every external host the framework ships: the
// compilers that turn a code blob into an extension artifact.
//
// It exists because no other package can see them all. Each host implementation
// imports ext/host to satisfy host.CompileFunc, so ext/host cannot import them
// back; a caller that wants the built-in hosts would otherwise have to find and
// register all five by hand.
//
// 包 bundled 注册框架随附的全部外部宿主：把代码块变为扩展 artifact 的编译器。
//
// 它存在是因为没有别的包能看见全部宿主。每个宿主实现为满足 host.CompileFunc 而
// import ext/host，故 ext/host 无法反向 import 它们；想要内置宿主的调用方否则
// 必须自己找出并注册全部五个。
package bundled
