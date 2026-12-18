#!/usr/bin/env python3
"""examples/mcp/server.py —— 一个最小的 MCP（Model Context Protocol）服务器，走 stdio。

只实现三件事：initialize、tools/list、tools/call。暴露一个工具 `upper`，把文本
转大写。它的存在只为演示：一个真实的、独立进程的 MCP 服务器，被 gocel 编译成
扩展后，其工具能被真实模型调用。

协议：按行分隔的 JSON-RPC 2.0。initialize 应答必须带 protocolVersion、
capabilities.tools、serverInfo——gocel 据此确认服务器支持工具。

运行：不由人直接运行；examples/mcp/main.go 会把它作为子进程启动。
"""
import json
import sys


def reply(req_id, result):
    sys.stdout.write(json.dumps({"jsonrpc": "2.0", "id": req_id, "result": result}) + "\n")
    sys.stdout.flush()


def error(req_id, code, message):
    sys.stdout.write(json.dumps({"jsonrpc": "2.0", "id": req_id, "error": {"code": code, "message": message}}) + "\n")
    sys.stdout.flush()


TOOLS = [
    {
        "name": "upper",
        "description": "Return the given text in upper case.",
        "inputSchema": {
            "type": "object",
            "properties": {"text": {"type": "string", "description": "The text to upper-case."}},
            "required": ["text"],
        },
    }
]


def main():
    for line in sys.stdin:
        line = line.strip()
        if not line:
            continue
        try:
            req = json.loads(line)
        except Exception:
            continue
        method = req.get("method", "")
        req_id = req.get("id")

        # 通知（无 id）不需要应答；客户端用它告知 initialized
        if req_id is None:
            continue

        if method == "initialize":
            reply(req_id, {
                "protocolVersion": "2024-11-05",
                "capabilities": {"tools": {}},
                "serverInfo": {"name": "gocel-example-mcp", "version": "0.1.0"},
            })
        elif method == "tools/list":
            reply(req_id, {"tools": TOOLS})
        elif method == "tools/call":
            params = req.get("params") or {}
            name = params.get("name", "")
            args = params.get("arguments") or {}
            if name != "upper":
                error(req_id, -32602, "unknown tool: " + name)
                continue
            text = str(args.get("text", ""))
            reply(req_id, {
                "content": [{"type": "text", "text": text.upper()}],
                "isError": False,
            })
        elif method == "ping":
            reply(req_id, {})
        else:
            error(req_id, -32601, "method not found: " + method)


if __name__ == "__main__":
    main()
