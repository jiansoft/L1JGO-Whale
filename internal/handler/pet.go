package handler

// Pet collar item IDs (amulets that store pet data).
const (
	petCollarNormal int32 = 40314
	petCollarHigher int32 = 40316
)

// IsPetCollar 判斷是否為寵物項圈。
func IsPetCollar(itemID int32) bool {
	return itemID == petCollarNormal || itemID == petCollarHigher
}
