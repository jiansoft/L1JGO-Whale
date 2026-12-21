package datatest

import (
	"errors"
	"testing"
)

func TestSharedTablesLoadOnceAndVerify(t *testing.T) {
	a, err := Items()
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := Items(); a != b {
		t.Fatal("同一資料表應只載入一次")
	}
	for name, load := range map[string]func() error{
		"npcs":       func() error { _, err := Npcs(); return err },
		"skills":     func() error { _, err := Skills(); return err },
		"sprs":       func() error { _, err := Sprs(); return err },
		"polymorphs": func() error { _, err := Polymorphs(); return err },
	} {
		if err := load(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if err := Verify(); err != nil {
		t.Fatalf("沒有修改時不應回報: %v", err)
	}
}

func TestUnchangedDetectsMutationAndLoadFailure(t *testing.T) {
	load := func() (*int, error) { return new(int), nil }
	v, _ := load()
	check := unchanged("x", v, load)
	if err := check(); err != nil {
		t.Fatal(err)
	}
	*v = 1
	if check() == nil {
		t.Fatal("修改過的資料應被抓到")
	}
	broken := unchanged("x", v, func() (*int, error) { return nil, errors.New("壞了") })
	if broken() == nil {
		t.Fatal("重新載入失敗應回報錯誤")
	}
}
