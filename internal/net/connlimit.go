package net

import (
	"net"
	"sync"
)

// connLimiter 限制同時連線總數與單一 IP 的連線數；上限不大於 0 代表不限制。
type connLimiter struct {
	maxTotal, maxPerIP int

	mu    sync.Mutex
	total int
	byIP  map[string]int
}

// acquire 佔用一個名額；超過上限時回傳 false。
func (l *connLimiter) acquire(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.maxTotal > 0 && l.total >= l.maxTotal || l.maxPerIP > 0 && l.byIP[ip] >= l.maxPerIP {
		return false
	}
	l.total++
	l.byIP[ip]++
	return true
}

func (l *connLimiter) release(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.total--
	if l.byIP[ip]--; l.byIP[ip] <= 0 {
		delete(l.byIP, ip)
	}
}

// limitedConn 在連線真正關閉時歸還名額；重複關閉只歸還一次。
type limitedConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *limitedConn) Close() error {
	c.once.Do(c.release)
	return c.Conn.Close()
}

// hostOf 取出位址中的 IP（不含埠號）。
func hostOf(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return host
}
