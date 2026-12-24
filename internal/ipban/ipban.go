// Package ipban 解析與比對封鎖的 IP，遊戲伺服器與網頁後台共用。
package ipban

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
)

// 一次最多封鎖的範圍：IPv4 前兩段、IPv6 前三段。再大就會擋到一大堆不相干的人。
const (
	minBits4 = 16
	minBits6 = 48
)

var (
	ErrFormat   = errors.New("IP 格式錯誤，例如 1.2.3.4、1.2.3.* 或 1.2.3.0/24")
	ErrTooBroad = errors.New("範圍太大，至少要指定前兩段，例如 1.2.*")
)

// Parse 解析管理者輸入的 IP：單一位址、結尾用 * 代表整段（與 l1j-tw 相同），或 CIDR。
func Parse(text string) (netip.Prefix, error) {
	text = strings.TrimSpace(text)
	if head, ok := strings.CutSuffix(text, ".*"); ok {
		return parseWildcard(head)
	}
	if p, err := netip.ParsePrefix(text); err == nil {
		return checked(p)
	}
	addr, err := netip.ParseAddr(text)
	if err != nil {
		return netip.Prefix{}, ErrFormat
	}
	return single(addr), nil
}

// parseWildcard 把 1.2.3.* 的前半段補零成 1.2.3.0/24。
func parseWildcard(head string) (netip.Prefix, error) {
	parts := strings.Count(head, ".") + 1
	if parts > 3 {
		return netip.Prefix{}, ErrFormat
	}
	addr, err := netip.ParseAddr(head + strings.Repeat(".0", 4-parts))
	if err != nil {
		return netip.Prefix{}, ErrFormat
	}
	return checked(netip.PrefixFrom(addr, parts*8))
}

func checked(p netip.Prefix) (netip.Prefix, error) {
	if p.Addr().Is4In6() {
		return netip.Prefix{}, ErrFormat
	}
	limit := minBits6
	if p.Addr().Is4() {
		limit = minBits4
	}
	if p.Bits() < limit {
		return netip.Prefix{}, ErrTooBroad
	}
	return p.Masked(), nil
}

func single(addr netip.Addr) netip.Prefix {
	addr = addr.Unmap().WithZone("")
	return netip.PrefixFrom(addr, addr.BitLen())
}

// FromAddr 取出連線位址中的 IP；addr 可以帶埠號。
func FromAddr(addr string) (netip.Prefix, bool) {
	if ap, err := netip.ParseAddrPort(addr); err == nil {
		return single(ap.Addr()), true
	}
	ip, err := netip.ParseAddr(addr)
	if err != nil {
		return netip.Prefix{}, false
	}
	return single(ip), true
}

// Text 是顯示用的寫法，單一位址不帶長度。
func Text(p netip.Prefix) string {
	if p.IsSingleIP() {
		return p.Addr().String()
	}
	return p.String()
}

// List 是封鎖名單。
type List []netip.Prefix

// Contains 回報連線位址是否在名單內；addr 可以帶埠號。
func (l List) Contains(addr string) bool {
	if len(l) == 0 {
		return false
	}
	ip, ok := FromAddr(addr)
	return ok && slices.ContainsFunc(l, func(p netip.Prefix) bool { return p.Contains(ip.Addr()) })
}
