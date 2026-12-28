package data

import "slices"

// testShops 是銀騎士村莊的「古代」商人：所有東西都賣 1 金幣，方便測試時拿裝備。
var testShops = func() []int32 {
	ids := []int32{81241, 81242, 81243, 81244} // 鎖鏈劍、奇古獸、龍騎士書板、記憶水晶
	for id := int32(81002); id <= 81029; id++ {
		ids = append(ids, id)
	}
	return ids
}()

// CloseTestShops 拿掉測試用的 1 金幣商店，回傳去掉這些商人的出生點。
func CloseTestShops(spawns []SpawnEntry, shops *ShopTable) []SpawnEntry {
	for _, id := range testShops {
		delete(shops.shops, id)
	}
	return slices.DeleteFunc(spawns, func(s SpawnEntry) bool { return slices.Contains(testShops, s.NpcID) })
}
