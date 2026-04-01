package mlb

func GetLevelName(sportID int) string {
	switch sportID {
	case SportMLB:
		return "MLB"
	case SportAAA:
		return "Triple-A"
	case SportAA:
		return "Double-A"
	case SportHighA:
		return "High-A"
	case SportSingleA:
		return "Single-A"
	case SportAFL:
		return "AFL"
	case SportWinterLeague:
		return "Winter League"
	case SportLIDOM:
		return "LIDOM"
	case SportLMP:
		return "LMP"
	default:
		return "Unknown"
	}
}

func AllSportIDs() []int {
	return []int{
		SportMLB,
		SportAAA,
		SportAA,
		SportHighA,
		SportSingleA,
		SportAFL,
		SportWinterLeague,
		SportLIDOM,
		SportLMP,
	}
}

func IsMinorLeague(sportID int) bool {
	switch sportID {
	case SportAAA, SportAA, SportHighA, SportSingleA:
		return true
	}
	return false
}
