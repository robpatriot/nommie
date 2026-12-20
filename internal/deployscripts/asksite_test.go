package deployscripts_test

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// Criterion 26: a backend is recognised by the API's own error, and the call
// carries no compatibility number.
func TestAskSiteAcceptsAnyErrorOfTheBackendAndSendsNoNumber(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var getMe []http.Header
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`<html><body><div id="root"></div></body></html>`))
	})
	mux.HandleFunc("POST /api/nommie.v1.UserService/GetMe", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		getMe = append(getMe, r.Header.Clone())
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"code":"failed_precondition","message":"x","details":[{"type":"nommie.v1.ErrorDetail","value":""}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	script := installScript(t, dir, "ask-site")
	res := run(dir, baseEnv(dir), "", "timeout", "60", script, srv.URL)
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q; want 0", res.code, res.stderr)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(getMe) == 0 {
		t.Fatal("no GetMe request reached the server")
	}
	for _, h := range getMe {
		if v := h.Values("X-Nommie-Compatibility"); len(v) != 0 {
			t.Errorf("GetMe carried X-Nommie-Compatibility %q; want none", v)
		}
	}
}
