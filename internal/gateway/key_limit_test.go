package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/provider"
)

// limitedUpstream is a provider whose every call uses 300 input and 50
// output tokens, counting the calls it is sent.
func limitedUpstream(t *testing.T, delay time.Duration) *atomic.Int64 {
	t.Helper()
	var calls atomic.Int64
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		time.Sleep(delay)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":300,"completion_tokens":50}}`)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "plan", Name: "Plan", Key: "upstream-secret", Chat: up.URL + "/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	return &calls
}

func setLimit(t *testing.T, id string, l *access.Limit) {
	t.Helper()
	if _, err := access.Update("limit-key", access.Change{Key: id, Limit: l}); err != nil {
		t.Fatal(err)
	}
}

// pinLimitClock holds the gateway's limit checks at a fixed past noon, so
// a test can't see its calls split across a midnight, a Monday or a 1st.
// The calls are still recorded at the real time, later than that, and a
// window counts every call from its start, so they all count in its window.
func pinLimitClock(t *testing.T) time.Time {
	t.Helper()
	at := time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local)
	limitClock = func() time.Time { return at }
	t.Cleanup(func() { limitClock = time.Now })
	return at
}

// A key with a limit written down is still served. Nothing is counted
// against the limit, and the request is not refused for it, whether or
// not a limiter is registered.
func TestKeyLimitDoesNotBlock(t *testing.T) {
	fresh(t)
	budget.Forget()
	now := pinLimitClock(t)
	calls := limitedUpstream(t, 0)
	keys, secrets := newCaller(t, "Capped")
	lim := &access.Limit{Period: "day", Tokens: 1}
	setLimit(t, keys[0].ID, lim)
	h := New().Handler()
	for i := range 3 {
		r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(chatReq))
		r.Header.Set("Authorization", "Bearer "+secrets[0])
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("call %d: %d %s", i, w.Code, w.Body.String())
		}
	}
	if calls.Load() != 3 {
		t.Fatal(calls.Load())
	}
	who := access.Identity{KeyID: keys[0].ID, KeyName: "Capped", Limit: lim}
	if _, refused := budget.Reserve(who, 10, "", now); refused != nil {
		t.Fatal(refused)
	}
	st := budget.Of(access.Key{ID: keys[0].ID, Limit: lim}, now)
	if st == nil || st.Spent || st.Tokens != 0 || st.Calls != 0 || st.TokenLimit != 1 {
		t.Fatalf("status %+v", st)
	}
	withoutLimits(t)
	r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(chatReq))
	r.Header.Set("Authorization", "Bearer "+secrets[0])
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("no limiter: %d %s", w.Code, w.Body.String())
	}
}

// geminiPathModel reads the model up to the method's colon, a colon in
// the model's own id included.
func TestGeminiPathModel(t *testing.T) {
	for path, want := range map[string]string{
		"/v1beta/models/plan/m1:generateContent":            "plan/m1",
		"/v1beta/models/gemini-3-pro:streamGenerateContent": "gemini-3-pro",
		"/v1beta/models/ollama/qwen3:8b:generateContent":    "ollama/qwen3:8b",
		"/v1beta/models/:generateContent":                   "",
		"/v1beta/models/m1":                                 "",
		"/v1/chat/completions":                              "",
	} {
		if got, _ := geminiPathModel(path); got != want {
			t.Errorf("geminiPathModel(%q) = %q, want %q", path, got, want)
		}
	}
}
