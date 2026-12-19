package gateway

import (
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/usage"
)

// 邮箱和 stdio 桥仍用这两个头标明调用方和它所在的目录。记忆服务已经去掉，
// 头的名字保持不变，已经装上的客户端不用改。
const (
	MemoryCwdHeader    = "X-Magpie-Cwd"
	MemoryClientHeader = "X-Magpie-Mcp-Client"
)

// flexCount 是模型可能写成数字、也可能写成字符串的个数；别的写法当成 0。
type flexCount int

func (c *flexCount) UnmarshalJSON(b []byte) error {
	if n := searchCountArg(b); n != nil {
		*c = flexCount(*n)
	}
	return nil
}

// memoryZone 是 memoryStamp 写入的时区。测试可以换掉它，不要去改 time.Local。
var memoryZone = func() *time.Location { return time.Local }

// memoryStamp 把时间写成带时区的本地时间，邮箱和记忆共用这一种写法。
func memoryStamp(t time.Time) string {
	return t.In(memoryZone()).Format("2006-01-02T15:04Z07:00")
}

// memoryAgent 把客户端自称的名字收成用量里的代理 id。库、空名和 magpie
// 自己的请求不算某个代理。
func memoryAgent(id string) string {
	l := strings.ToLower(strings.TrimSpace(id))
	if strings.HasPrefix(l, "codex") {
		return "codex"
	}
	if l == "" || l == "magpie" || l == "other" || l == "go-http-client" || usage.IsLibrary(l) {
		return ""
	}
	return id
}

// rootDirs 取出 file URI 里的目录。
func rootDirs(uris []string) []string {
	out := []string{}
	for _, u := range uris {
		p, err := url.Parse(u)
		if err != nil || p.Scheme != "file" || p.Path == "" {
			continue
		}
		d := filepath.FromSlash(p.Path)
		if len(d) > 2 && d[0] == filepath.Separator && d[2] == ':' {
			d = d[1:]
		}
		out = append(out, d)
	}
	return out
}

// memoryClients 记住 initialize 时客户端报的名字，按会话 id 查。
// 邮箱用它认出之后不再带 User-Agent 的调用。
var memoryClients = &sessionClients{m: map[string]sessionClient{}}

type sessionClient struct {
	agent string
	at    time.Time
}

type sessionClients struct {
	mu sync.Mutex
	m  map[string]sessionClient
}

const (
	memoryClientsKept = 1024
	memoryClientsFor  = 24 * time.Hour
)

func (c *sessionClients) set(sid, agent string) {
	if sid == "" || agent == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if len(c.m) >= memoryClientsKept {
		for k, v := range c.m {
			if now.Sub(v.at) > memoryClientsFor {
				delete(c.m, k)
			}
		}
		for k := range c.m {
			if len(c.m) < memoryClientsKept {
				break
			}
			delete(c.m, k)
		}
	}
	c.m[sid] = sessionClient{agent, now}
}

func (c *sessionClients) of(sid string) string {
	if sid == "" {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.m[sid].agent
}

// rememberMemoryClient 把 initialize 里的客户端名字记在这次会话上。
func rememberMemoryClient(r *http.Request, m mcpMessage) {
	var p struct {
		ClientInfo struct {
			Name string `json:"name"`
		} `json:"clientInfo"`
	}
	if json.Unmarshal(m.Params, &p) != nil {
		return
	}
	agent := memoryAgent(usage.AgentOf(p.ClientInfo.Name))
	sid := r.Header.Get("Mcp-Session-Id")
	if x, _ := r.Context().Value(mcpExchangeKey{}).(*mcpExchange); x != nil && sid == "" {
		sid = x.w.Header().Get("Mcp-Session-Id")
	}
	memoryClients.set(sid, agent)
}
