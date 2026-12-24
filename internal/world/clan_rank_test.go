package world

import (
	"slices"
	"testing"
)

func TestClanRankGroups(t *testing.T) {
	lords := []int16{ClanRankPrince, ClanRankLeaguePrince}
	officers := append([]int16{ClanRankGuardian, ClanRankLeagueVicePrince, ClanRankLeagueGuardian}, lords...)
	for rank := range int16(12) {
		if got := IsClanLord(rank); got != slices.Contains(lords, rank) {
			t.Errorf("IsClanLord(%d) = %v", rank, got)
		}
		if got := IsClanOfficer(rank); got != slices.Contains(officers, rank) {
			t.Errorf("IsClanOfficer(%d) = %v", rank, got)
		}
	}
}
