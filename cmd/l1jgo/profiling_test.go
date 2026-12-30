package main

import (
	"net/http"
	"testing"

	"go.uber.org/zap"
)

func TestServeProfiling(t *testing.T) {
	log := zap.NewNop()
	bound, stop, err := serveProfiling("", log)
	if err != nil || bound != "" {
		t.Fatalf("沒設就不開：%q %v", bound, err)
	}
	stop()
	for _, addr := range []string{"6060", ":6060", "0.0.0.0:6060", "192.168.1.5:6060", "localhost:6060", "127.0.0.1:999999"} {
		if _, _, err := serveProfiling(addr, log); err == nil {
			t.Errorf("%q 不該接受", addr)
		}
	}
	bound, stop, err = serveProfiling("127.0.0.1:0", log)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	res, err := http.Get("http://" + bound + "/debug/pprof/cmdline")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Errorf("狀態碼 %d", res.StatusCode)
	}
}
