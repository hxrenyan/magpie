package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
)

// keyCall sends body to path with secret as the gateway key.
func keyCall(h http.Handler, secret, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+secret)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// A limit written for some models does not refuse those models.
func TestKeyModelLimitDoesNotBlock(t *testing.T) {
	fresh(t)
	limitedUpstream(t, 0)
	keys, secrets := newCaller(t, "Capped")
	setLimit(t, keys[0].ID, &access.Limit{Period: "day", Tokens: 1, Models: []string{"plan/*"}})
	h := New().Handler()
	for i := range 3 {
		w := keyCall(h, secrets[0], "/v1/chat/completions", `{"model":"plan/m1","messages":[{"role":"user","content":"hi"}]}`)
		if w.Code != 200 {
			t.Fatalf("call %d: %d %s", i, w.Code, w.Body.String())
		}
	}
}
