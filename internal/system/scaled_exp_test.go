package system

import (
	"math"
	"testing"
)

func TestScaledExp(t *testing.T) {
	for _, c := range []struct {
		exp  int32
		rate float64
		want int32
	}{
		{100, 1, 100},
		{100, 2.5, 250},
		{100, 0, 0}, // 0 倍沒有經驗（Java 直接相乘）
		{100, -1, 0},
		{math.MaxInt32, 3, math.MaxInt32}, // 原本溢位
		{100, math.NaN(), 0},
		{100, math.Inf(1), math.MaxInt32},
	} {
		if got := scaledExp(c.exp, c.rate); got != c.want {
			t.Errorf("scaledExp(%d, %v)=%d，預期 %d", c.exp, c.rate, got, c.want)
		}
	}
}
