package ipban

import (
	"errors"
	"net/netip"
	"testing"
)

func TestParse(t *testing.T) {
	for _, tt := range []struct {
		in, want string
		err      error
	}{
		{"1.2.3.4", "1.2.3.4", nil},
		{" 1.2.3.4 ", "1.2.3.4", nil},
		{"1.2.3.*", "1.2.3.0/24", nil},
		{"1.2.*", "1.2.0.0/16", nil},
		{"1.2.3.77/24", "1.2.3.0/24", nil},
		{"1.2.3.4/32", "1.2.3.4", nil},
		{"::ffff:1.2.3.4", "1.2.3.4", nil},
		{"2001:db8::1", "2001:db8::1", nil},
		{"fe80::1%eth0", "fe80::1", nil},
		{"2001:db8:1::/48", "2001:db8:1::/48", nil},
		{"1.*", "", ErrTooBroad},
		{"0.0.0.0/0", "", ErrTooBroad},
		{"2001:db8::/32", "", ErrTooBroad},
		{"::ffff:1.2.3.0/120", "", ErrFormat},
		{"*", "", ErrFormat},
		{"1.2.3.4.*", "", ErrFormat},
		{"1.x.*", "", ErrFormat},
		{"1.2.3", "", ErrFormat},
		{"1.2.3.4:7001", "", ErrFormat},
		{"壞人", "", ErrFormat},
		{"", "", ErrFormat},
	} {
		p, err := Parse(tt.in)
		if !errors.Is(err, tt.err) {
			t.Errorf("Parse(%q) 錯誤 %v，應為 %v", tt.in, err, tt.err)
			continue
		}
		if err == nil && Text(p) != tt.want {
			t.Errorf("Parse(%q)=%s，應為 %s", tt.in, Text(p), tt.want)
		}
	}
}

func TestListContains(t *testing.T) {
	var list List
	if list.Contains("1.2.3.4") {
		t.Fatal("空名單不可擋人")
	}
	for _, text := range []string{"1.2.3.4", "10.0.0.*", "2001:db8::1"} {
		p, err := Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		list = append(list, p)
	}
	for addr, want := range map[string]bool{
		"1.2.3.4": true, "1.2.3.4:50000": true, "::ffff:1.2.3.4": true, "[::ffff:1.2.3.4]:50000": true,
		"1.2.3.5": false, "1.2.3.40": false,
		"10.0.0.255": true, "10.0.1.0": false,
		"[2001:db8::1%eth0]:50000": true, "2001:db8::2": false,
		"pipe": false, "": false,
	} {
		if got := list.Contains(addr); got != want {
			t.Errorf("Contains(%q)=%v，應為 %v", addr, got, want)
		}
	}
}

func TestFromAddr(t *testing.T) {
	if p, ok := FromAddr("1.2.3.4:7001"); !ok || p != netip.MustParsePrefix("1.2.3.4/32") {
		t.Fatalf("取出 IP %v %v", p, ok)
	}
	if _, ok := FromAddr("pipe"); ok {
		t.Fatal("不是 IP 的位址要回報失敗")
	}
}
