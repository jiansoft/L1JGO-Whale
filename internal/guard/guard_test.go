package guard

import (
	"strings"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestRun(t *testing.T) {
	core, logs := observer.New(zap.ErrorLevel)
	log := zap.New(core)

	ran := false
	if !Run(log, "正常", func() { ran = true }) || !ran || logs.Len() != 0 {
		t.Fatalf("正常執行 ran=%v 日誌=%d", ran, logs.Len())
	}
	if Run(log, "備份", func() { panic("壞掉了") }) {
		t.Fatal("panic 後要回報沒有完成")
	}
	if logs.Len() != 1 {
		t.Fatalf("日誌 %d 筆，應為 1", logs.Len())
	}
	fields := logs.All()[0].ContextMap()
	stack, _ := fields["stack"].(string)
	if fields["task"] != "備份" || fields["panic"] != "壞掉了" || !strings.Contains(stack, "guard_test.go") {
		t.Fatalf("日誌要有工作名稱、原因與出錯位置：%v", fields)
	}
}
