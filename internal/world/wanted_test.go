package world

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestWantedLastsOneDay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &PlayerInfo{}
		check := func(when string, wanted, elf bool) {
			t.Helper()
			if p.Wanted() != wanted || p.ElfWanted() != elf {
				t.Errorf("%s：警衛追殺=%v 守護神追殺=%v", when, p.Wanted(), p.ElfWanted())
			}
		}
		check("沒殺過人", false, false)
		p.LastPK = new(time.Now())
		check("剛殺人", true, false)
		time.Sleep(12 * time.Hour)
		p.LastElfPK = new(time.Now())
		time.Sleep(12 * time.Hour)
		check("滿一天", true, true)
		time.Sleep(time.Second)
		check("超過一天", false, true)
		time.Sleep(12 * time.Hour)
		check("同族也超過一天", false, false)
	})
}
