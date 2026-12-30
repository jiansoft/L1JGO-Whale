package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/pprof"
	"time"

	"go.uber.org/zap"
)

// pprofEnv 是開啟 pprof 端點的環境變數，例如 127.0.0.1:6060；沒設就不開。
const pprofEnv = "L1JGO_PPROF"

// serveProfiling 開啟 pprof 端點，給效能分析與 PGO 取樣用。
// 只接受本機的 IP：profile 看得到程式內部，端點也沒有密碼。
// addr 是空的代表不開；bound 是實際聽的位址。
func serveProfiling(addr string, log *zap.Logger) (bound string, stop func(), err error) {
	if addr == "" {
		return "", func() {}, nil
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return "", nil, fmt.Errorf("%s 的值 %q 不是「IP:埠號」: %w", pprofEnv, addr, err)
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return "", nil, fmt.Errorf("%s 只能用本機位址（127.0.0.1 或 ::1），不能是 %q", pprofEnv, addr)
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return "", nil, fmt.Errorf("開啟 pprof 端點: %w", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	// 不設 WriteTimeout：取 profile 要持續好幾十秒
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Warn("pprof 端點停止", zap.Error(err))
		}
	}()
	log.Info("pprof 端點已開啟", zap.String("位址", listener.Addr().String()))
	return listener.Addr().String(), func() { _ = srv.Close() }, nil
}
