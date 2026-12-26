package world

import "time"

// wantedFor 是殺人之後被追殺多久，下線也照樣計時。
const wantedFor = 24 * time.Hour

// Wanted 回報警衛會不會追殺這名玩家（Java: L1PcInstance.isWanted）。
func (p *PlayerInfo) Wanted() bool { return recentPK(p.LastPK) }

// ElfWanted 回報妖精森林的守護神會不會追殺這名殺過同族的妖精（Java: L1PcInstance.isWantedForElf）。
func (p *PlayerInfo) ElfWanted() bool { return recentPK(p.LastElfPK) }

func recentPK(at *time.Time) bool { return at != nil && time.Since(*at) <= wantedFor }
