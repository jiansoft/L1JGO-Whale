package webui

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// 有密碼時要求 Basic Auth；本機模式只接受 loopback 的 Host。
func TestGuardPasswordAndHost(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	serve := func(password, host, try string) int {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Host = host
		if try != "" {
			r.SetBasicAuth("x", try)
		}
		w := httptest.NewRecorder()
		(&app{cfg: config{Password: password}}).guard(next).ServeHTTP(w, r)
		return w.Code
	}
	for _, c := range []struct {
		password, host, try string
		want                int
	}{
		{"pw", "example.com", "", http.StatusUnauthorized},
		{"pw", "example.com", "bad", http.StatusUnauthorized},
		{"pw", "example.com", "pw", http.StatusNoContent},
		{"", "127.0.0.1:8080", "", http.StatusNoContent},
		{"", "localhost", "", http.StatusNoContent},
		{"", "[::1]:8080", "", http.StatusNoContent},
		{"", "evil.example:8080", "", http.StatusForbidden},
		{"", "evil.example", "", http.StatusForbidden},
	} {
		if got := serve(c.password, c.host, c.try); got != c.want {
			t.Errorf("密碼=%q Host=%q 輸入=%q：%d，應為 %d", c.password, c.host, c.try, got, c.want)
		}
	}
}
