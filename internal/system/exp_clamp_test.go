package system

import "testing"

// 對齊 Java L1PcInstance.addExp：超過 MAX_EXP 截斷，且不得 int32 溢位成負數。
func TestClampPlayerExpCapsAtJavaMaxExp(t *testing.T) {
	if got := clampPlayerExp(playerMaxExp-10, 100); got != playerMaxExp {
		t.Fatalf("got=%d want=%d", got, playerMaxExp)
	}
	if got := clampPlayerExp(playerMaxExp, 2_000_000_000); got != playerMaxExp {
		t.Fatalf("溢位未截斷 got=%d", got)
	}
	if got := clampPlayerExp(100, -500); got != 0 {
		t.Fatalf("負值未夾到 0 got=%d", got)
	}
	if got := clampPlayerExp(1000, 234); got != 1234 {
		t.Fatalf("一般累加 got=%d", got)
	}
}
