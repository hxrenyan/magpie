package browsermcp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/gateway"
)

// Each line goes to the gateway's browser server with this process's
// session, and its answer comes back a line; a notification is answered
// nothing, and a gateway that can't be reached is said so, by id.
func TestBridgePassesLinesWithItsSession(t *testing.T) {
	var mu sync.Mutex
	var sessions []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != gateway.BrowserMCPPath || r.Header.Get("Authorization") != "Bearer "+gateway.Token {
			http.Error(w, "wrong", 400)
			return
		}
		mu.Lock()
		sessions = append(sessions, r.Header.Get(gateway.BrowserSessionHeader))
		mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		var m struct {
			ID     json.RawMessage
			Method string
		}
		json.Unmarshal(b, &m)
		if len(m.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"method": m.Method}})
	}))
	defer srv.Close()
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}` + "\n" +
		`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n\n" +
		`{"jsonrpc":"2.0","id":"b","method":"tools/list"}` + "\n")
	var out bytes.Buffer
	if err := serve(in, &out, srv.URL); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || !strings.Contains(out.String(), `"method":"initialize"`) || !strings.Contains(out.String(), `"id":"b"`) {
		t.Fatalf("out: %q", out.String())
	}
	if len(sessions) != 3 || sessions[0] == "" || sessions[0] != sessions[1] || sessions[1] != sessions[2] {
		t.Fatalf("sessions: %q", sessions)
	}

	out.Reset()
	srv.Close()
	if err := serve(strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"tools/list"}`+"\n"), &out, srv.URL); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"id":7`) || !strings.Contains(out.String(), "magpie isn't running") {
		t.Fatalf("gateway gone: %q", out.String())
	}
}

// A bridge pointed at the gateway's LAN address must use the sharing key,
// just as an agent wired to that address does. The built-in magpie token is
// accepted only for loopback requests.
func TestBridgeUsesLANKeyForNonLoopbackGateway(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MAGPIE_ADDR", "192.0.2.1:3425") // the gateway pinned to that address
	if err := access.ConfigureLAN(true, false); err != nil {
		t.Fatal(err)
	}
	want := access.LANSecret()
	if want == "" {
		t.Fatal("LAN key was not created")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+want {
			http.Error(w, "wrong authorization: "+got, http.StatusUnauthorized)
			return
		}
		b, _ := io.ReadAll(r.Body)
		var m struct{ ID json.RawMessage }
		json.Unmarshal(b, &m)
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{}})
	}))
	defer srv.Close()
	client := &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		r.URL.Scheme, r.URL.Host = strings.SplitN(srv.URL, "://", 2)[0], strings.SplitN(srv.URL, "://", 2)[1]
		return http.DefaultTransport.RoundTrip(r)
	})}
	var out bytes.Buffer
	b := &bridge{base: "http://192.0.2.1:3425", path: gateway.SearchMCPPath, title: "Magpie Web Search", client: client, out: &out}
	if err := relay(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`+"\n"), b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"id":1`) || strings.Contains(out.String(), "401") {
		t.Fatalf("bridge output: %q", out.String())
	}
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// `magpie mcp search` passes each line to the gateway's web search server,
// with no browser session, and a gateway that can't be reached names
// Magpie Web Search.
func TestSearchBridgePassesLines(t *testing.T) {
	var mu sync.Mutex
	var paths, sessions []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+gateway.Token {
			http.Error(w, "wrong", 400)
			return
		}
		mu.Lock()
		paths = append(paths, r.URL.Path)
		sessions = append(sessions, r.Header.Get(gateway.BrowserSessionHeader))
		mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		var m struct {
			ID     json.RawMessage
			Method string
		}
		json.Unmarshal(b, &m)
		if len(m.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"method": m.Method}})
	}))
	defer srv.Close()
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}` + "\n" +
		`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"web_search","arguments":{"query":"magpie"}}}` + "\n")
	var out bytes.Buffer
	if err := serveSearch(in, &out, srv.URL); err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(out.String()), "\n"); len(lines) != 2 || !strings.Contains(out.String(), `"method":"tools/call"`) {
		t.Fatalf("out: %q", out.String())
	}
	if len(paths) != 3 || paths[0] != gateway.SearchMCPPath || paths[2] != gateway.SearchMCPPath || strings.Join(sessions, "") != "" {
		t.Fatalf("paths %q, sessions %q", paths, sessions)
	}

	out.Reset()
	srv.Close()
	if err := serveSearch(strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"tools/list"}`+"\n"), &out, srv.URL); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"id":7`) || !strings.Contains(out.String(), "Magpie Web Search can't be reached") {
		t.Fatalf("gateway gone: %q", out.String())
	}
}

// magpie mcp vision relays each line to the gateway's image recognition
// server, a relative image path made the agent's folder's on the way
// (the gateway can't know where the agent runs), and says so by id when
// the gateway can't be reached (matrix0487 on Discord).
func TestVisionBridgePassesLines(t *testing.T) {
	var mu sync.Mutex
	var paths, images []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+gateway.Token {
			http.Error(w, "wrong", 400)
			return
		}
		b, _ := io.ReadAll(r.Body)
		var m struct {
			ID     json.RawMessage
			Method string
			Params struct {
				Arguments struct{ Image string }
			}
		}
		json.Unmarshal(b, &m)
		mu.Lock()
		paths = append(paths, r.URL.Path)
		images = append(images, m.Params.Arguments.Image)
		mu.Unlock()
		if len(m.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"method": m.Method}})
	}))
	defer srv.Close()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	in := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}` + "\n" +
		`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"analyze_image","arguments":{"image":"shots/a.png","prompt":"what"}}}` + "\n")
	var out bytes.Buffer
	if err := serveVision(in, &out, srv.URL, nil); err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(out.String()), "\n"); len(lines) != 2 || !strings.Contains(out.String(), `"id":2`) {
		t.Fatalf("out: %q", out.String())
	}
	// the bridge passes messages side by side, so they reach the gateway
	// in any order: the one image named is the call's
	named := slices.DeleteFunc(slices.Clone(images), func(v string) bool { return v == "" })
	if len(paths) != 3 || slices.ContainsFunc(paths, func(p string) bool { return p != gateway.VisionMCPPath }) || len(named) != 1 || named[0] != filepath.Join(wd, "shots", "a.png") {
		t.Fatalf("paths %q, images %q", paths, images)
	}

	out.Reset()
	srv.Close()
	if err := serveVision(strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"tools/list"}`+"\n"), &out, srv.URL, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"id":7`) || !strings.Contains(out.String(), "Magpie Image Recognition can't be reached") {
		t.Fatalf("gateway gone: %q", out.String())
	}
	if err := RunVision([]string{"extra"}); err == nil {
		t.Fatal("an argument was taken")
	}
}

func TestVisionBridgeReadsWSLPaths(t *testing.T) {
	wd := t.TempDir()
	t.Chdir(wd)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var call struct {
			ID     int
			Params struct {
				Arguments struct{ Image string }
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&call); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		if r.URL.Path != gateway.VisionMCPPath {
			t.Errorf("request path = %q", r.URL.Path)
		}
		json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0", "id": call.ID, "result": call.Params.Arguments.Image,
		})
	}))
	defer srv.Close()
	t.Setenv("MAGPIE_GATEWAY", srv.URL)

	const share = `\\wsl$\Magpie-7929-Test`
	cases := []struct {
		image, want string
	}{
		{"/home/me/image.png", share + `\home\me\image.png`},
		{"file:///home/me/image%20one.png", share + `\home\me\image one.png`},
		{"/win/c/shots/image.png", `C:\shots\image.png`},
		{"~/image.png", share + `\home\me\image.png`},
		{"./image.png", filepath.Join(wd, "image.png")},
		{`C:\shots\image.png`, `C:\shots\image.png`},
		{"https://example.com/image.png", "https://example.com/image.png"},
		{"data:image/png;base64,aGVsbG8=", "data:image/png;base64,aGVsbG8="},
	}
	in, err := os.CreateTemp(wd, "stdin")
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	for id, tc := range cases {
		image, _ := json.Marshal(tc.image)
		if _, err := fmt.Fprintf(in, `{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"analyze_image","arguments":{"image":%s}}}`+"\n", id+1, image); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := in.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	out, err := os.CreateTemp(wd, "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	stdin, stdout := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = in, out
	defer func() { os.Stdin, os.Stdout = stdin, stdout }()
	if err := RunVision([]string{"--wsl", "Magpie-7929-Test", "--mount", "/win", "--home", "/home/me"}); err != nil {
		t.Fatal(err)
	}
	if _, err := out.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	results := map[int]string{}
	decoder := json.NewDecoder(out)
	for decoder.More() {
		var response struct {
			ID     int
			Result string
		}
		if err := decoder.Decode(&response); err != nil {
			t.Fatal(err)
		}
		results[response.ID] = response.Result
	}
	for id, tc := range cases {
		if got := results[id+1]; got != tc.want {
			t.Errorf("image %q: gateway saw %q, want %q", tc.image, got, tc.want)
		}
	}
}

// Only analyze_image's relative path is made the folder's: an absolute
// path, the home's, a URL, a drive, another tool and another method go as
// written, byte for byte.
func TestImageFromLeavesTheRest(t *testing.T) {
	wd := t.TempDir()
	call := func(name, image string) string {
		return `{"jsonrpc":"2.0","id":"x-1","method":"tools/call","params":{"name":"` + name + `","arguments":{"image":"` + image + `"}}}`
	}
	abs := filepath.Join(wd, "abs.png")
	absJSON, _ := json.Marshal(abs)
	for _, line := range []string{
		`{"jsonrpc":"2.0","id":"x-1","method":"tools/call","params":{"name":"analyze_image","arguments":{"image":` + string(absJSON) + `}}}`,
		call("analyze_image", "~/a.png"),
		call("analyze_image", "https://example.com/a.png"),
		call("analyze_image", "data:image/png;base64,aGVsbG8="),
		call("analyze_image", "file:///a.png"),
		call("analyze_image", "C:/shots/a.png"),
		call("generate_image", "a.png"),
		`{"jsonrpc":"2.0","id":3,"method":"tools/list","params":{"image":"a.png"}}`,
		`not json`,
	} {
		if got := string(imageFrom([]byte(line), wd, nil)); got != line {
			t.Errorf("%s\n became %s", line, got)
		}
	}
	got := imageFrom([]byte(call("analyze_image", "a.png")), wd, nil)
	var m struct {
		ID     string
		Params struct {
			Arguments struct{ Image string }
		}
	}
	if err := json.Unmarshal(got, &m); err != nil || m.ID != "x-1" || m.Params.Arguments.Image != filepath.Join(wd, "a.png") {
		t.Fatalf("relative: %s", got)
	}
}

// Behind magpie's MCP router this one process serves every agent, so a
// call that names its caller's session in _meta goes on in that session,
// each caller in a tab of its own; every other message, and a call with
// no such session, goes in this process's own.
func TestBridgeTakesTheRoutersCaller(t *testing.T) {
	own := "stdio-abc"
	for _, c := range []struct{ body, want string }{
		{`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"browser_tabs","_meta":{"magpie/session":"hub-claude-1"}}}`, "hub:hub-claude-1"},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"browser_tabs","_meta":{"magpie/session":" "}}}`, own},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"browser_tabs"}}`, own},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"magpie/session":"hub-claude-1"}}}`, own},
		{`not json`, own},
	} {
		if got := callerSession([]byte(c.body), own); got != c.want {
			t.Errorf("%s: %q, want %q", c.body, got, c.want)
		}
	}
}
func TestClientName(t *testing.T) {
	for in, want := range map[string]string{
		`{"method":"initialize","params":{"clientInfo":{"name":" codex-mcp-client "}}}`: "codex-mcp-client",
		`{"method":"tools/call","params":{"clientInfo":{"name":"codex"}}}`:              "",
		`{"method":"initialize","params":{"clientInfo":{"name":"a\nb"}}}`:               "",
		`not json`: "",
	} {
		if got := clientName([]byte(in)); got != want {
			t.Errorf("clientName(%s) = %q, want %q", in, got, want)
		}
	}
}

func TestBridgeKeepsTheSharingKeyFromAnotherComputer(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MAGPIE_ADDR", "192.0.2.1:3425")
	if err := access.ConfigureLAN(true, false); err != nil {
		t.Fatal(err)
	}
	key := access.LANSecret()
	if key == "" {
		t.Fatal("LAN key was not created")
	}
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		var m struct{ ID json.RawMessage }
		json.Unmarshal(b, &m)
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{}})
	}))
	defer srv.Close()
	client := &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		r.URL.Scheme, r.URL.Host = strings.SplitN(srv.URL, "://", 2)[0], strings.SplitN(srv.URL, "://", 2)[1]
		return http.DefaultTransport.RoundTrip(r)
	})}
	for _, base := range []string{"http://198.51.100.7:3425", "http://friend.example:3425", "https://magpie.example.com"} {
		got = ""
		var out bytes.Buffer
		b := &bridge{base: base, path: gateway.SessionsMCPPath, title: "Magpie Sessions", client: client, out: &out}
		if err := relay(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`+"\n"), b); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(got, key) || got != "Bearer "+gateway.Token {
			t.Errorf("%s was sent %q, want the loopback token, never the sharing key", base, got)
		}
	}
}
func TestServeMailboxStreamsSSEAndCancels(t *testing.T) {
	gate := make(chan struct{})
	var closeGate sync.Once
	unlock := func() { closeGate.Do(func() { close(gate) }) }
	defer unlock()
	var accept string
	cancelled := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accept = r.Header.Get("Accept")
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		json.NewDecoder(r.Body).Decode(&msg)
		if string(msg.ID) == "2" {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			fl, _ := w.(http.Flusher)
			io.WriteString(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\",\"params\":{\"progressToken\":\"c\",\"progress\":1}}\n\n")
			if fl != nil {
				fl.Flush()
			}
			<-r.Context().Done()
			cancelled <- struct{}{}
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fl, _ := w.(http.Flusher)
		io.WriteString(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\",\"params\":{\"progressToken\":\"t\",\"progress\":1}}\n\n")
		if fl != nil {
			fl.Flush()
		}
		select {
		case <-gate:
		case <-r.Context().Done():
			return
		}
		io.WriteString(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"content\":[{\"type\":\"text\",\"text\":\"done\"}]}}\n\n")
		if fl != nil {
			fl.Flush()
		}
	}))
	defer srv.Close()

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- serveMailbox(inR, outW, srv.URL, t.TempDir())
		outW.Close()
	}()

	lines := make(chan string, 8)
	go func() {
		sc := bufio.NewScanner(outR)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()

	// 1. Progress notification arrives on stdout BEFORE the final result is released.
	io.WriteString(inW, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"wait","arguments":{"channel":"c","timeout":300},"_meta":{"progressToken":"t"}}}`+"\n")
	select {
	case l := <-lines:
		if !strings.Contains(l, `"notifications/progress"`) || !strings.Contains(l, `"progressToken":"t"`) {
			t.Fatalf("first stdout line: %s, want notifications/progress", l)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("progress notification was not flushed before final response")
	}
	if !strings.Contains(accept, "text/event-stream") {
		t.Fatalf("Accept header %q lacks text/event-stream", accept)
	}
	unlock()
	select {
	case l := <-lines:
		if !strings.Contains(l, `"id":1`) || !strings.Contains(l, `"done"`) {
			t.Fatalf("second stdout line: %s, want final result", l)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("final response did not arrive")
	}

	// 2. notifications/cancelled cancels the in-flight HTTP request immediately.
	io.WriteString(inW, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"wait","arguments":{"channel":"c","timeout":300},"_meta":{"progressToken":"c"}}}`+"\n")
	select {
	case l := <-lines:
		if !strings.Contains(l, `"notifications/progress"`) {
			t.Fatalf("second call first line: %s", l)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("second call progress did not arrive")
	}
	io.WriteString(inW, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":2}}`+"\n")
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("in-flight mailbox wait was not cancelled by notifications/cancelled")
	}

	inW.Close()
	if err := <-done; err != nil {
		t.Fatalf("serveMailbox: %v", err)
	}
}
