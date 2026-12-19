package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
)

// mcpPostTo 把 body 发到 path，从 addr 来，hdr 是成对的请求头。
func mcpPostTo(h http.Handler, path, addr, body string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.RemoteAddr = addr
	r.Host = "127.0.0.1:3425"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// toolsList 和 toolsCall 是枢纽测试用来问 MCP 的 JSON-RPC 报文。
const toolsList = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`

func toolsCall(name, args string) string {
	return `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"` + name + `","arguments":` + args + `}}`
}
