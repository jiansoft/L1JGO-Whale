package handler

import (
	"fmt"
	"os"
	"testing"

	"github.com/l1jgo/server/internal/data/datatest"
)

// TestMain 在全部測試結束後確認沒有測試改壞共用資料表（見 datatest 套件說明）。
func TestMain(m *testing.M) {
	code := m.Run()
	if err := datatest.Verify(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
	}
	os.Exit(code)
}
