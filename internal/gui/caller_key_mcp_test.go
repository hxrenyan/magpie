package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
)

// 网关页列出密钥可以限定的 MCP 服务：现在只有 magpie 自己的，并记住选中的项。
func TestCallerKeyMCPRoutes(t *testing.T) {
	sandboxHome(t)
	mux := http.NewServeMux()
	callerKeyRoutes(mux)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w
	}
	var l struct{ Servers []keyMCPJSON }
	if w := request("GET", "/api/caller-keys/mcp", ""); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &l) != nil {
		t.Fatal(w.Code, w.Body)
	}
	var names []string
	for _, s := range l.Servers {
		names = append(names, s.Name)
		if s.Tools == nil {
			t.Fatalf("%s: tools null", s.Name)
		}
		if s.Name == "magpie-browser" && (!s.Own || !slices.Equal(s.Tools, []string{"browser"})) {
			t.Fatalf("browser %+v", s)
		}
	}
	if !slices.Contains(names, "magpie-browser") {
		t.Fatal("servers", names)
	}
	var s struct{ Keys []access.Key }
	if w := request("POST", "/api/caller-keys/add-key", `{"name":"Phone"}`); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &s) != nil {
		t.Fatal(w.Code, w.Body)
	}
	id := s.Keys[0].ID
	if w := request("POST", "/api/caller-keys/mcp-key", `{"key":"`+id+`","mcp":["magpie-browser"]}`); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &s) != nil {
		t.Fatal(w.Code, w.Body)
	}
	if !slices.Equal(s.Keys[0].MCP, []string{"magpie-browser"}) {
		t.Fatal("kept", s.Keys[0].MCP)
	}
	if w := request("POST", "/api/caller-keys/mcp-key", `{"key":"`+id+`","mcp":["github/"]}`); w.Code == 200 {
		t.Fatal("took a bad entry", w.Body)
	}
	// a fresh value: an omitted mcp would keep the last decode's
	s = struct{ Keys []access.Key }{}
	if w := request("POST", "/api/caller-keys/mcp-key", `{"key":"`+id+`","mcp":[]}`); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &s) != nil || len(s.Keys[0].MCP) != 0 {
		t.Fatal(w.Code, w.Body)
	}
}
