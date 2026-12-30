package control

const (
	eventSync     = 0
	eventKey      = 1
	eventRelative = 2
	syncDropped   = 3
)

const (
	keyQ            = 16
	keyRightControl = 97
	keyA            = 30
	keyZ            = 44
	keyVolumeUp     = 115
	buttonLeft      = 0x110
)

const (
	androidHome      = 3
	androidBack      = 4
	androidAppSwitch = 187
	androidWakeup    = 224
)

const (
	keyboardID = 1
	mouseID    = 2
	mediaID    = 3
)

var shortcuts = map[uint16]uint32{35: androidHome, 48: androidBack, 31: androidAppSwitch}

var digits = map[uint16]int{11: 0, 2: 1, 3: 2, 4: 3, 5: 4, 6: 5, 7: 6, 8: 7, 9: 8, 10: 9}

var hidToLinux = []uint16{
	0, 0, 0, 0, 30, 48, 46, 32, 18, 33, 34, 35, 23, 36, 37, 38, 50, 49, 24, 25, 16, 19, 31, 20, 22, 47, 17, 45,
	21, 44, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 28, 1, 14, 15, 57, 12, 13, 26, 27, 43, 43, 39, 40, 41, 51, 52, 53,
	58, 59, 60, 61, 62, 63, 64, 65, 66, 67, 68, 87, 88, 99, 70, 119, 110, 102, 104, 111, 107, 109, 106, 105,
	108, 103, 69, 98, 55, 74, 78, 96, 79, 80, 81, 75, 76, 77, 71, 72, 73, 82, 83, 86, 127,
}

var usages = func() map[uint16]byte {
	table := map[uint16]byte{}
	for usage, code := range hidToLinux {
		if _, taken := table[code]; code != 0 && !taken {
			table[code] = byte(usage)
		}
	}
	return table
}()

var modifiers = map[uint16]byte{29: 1, 42: 2, 56: 4, 125: 8, 97: 16, 54: 32, 100: 64, 126: 128}

var mediaKeys = map[uint16]uint16{113: 0xE2, 114: 0xEA, 115: 0xE9, 163: 0xB5, 164: 0xCD, 165: 0xB6, 166: 0xB7}

var buttons = map[uint16]byte{0x110: 1, 0x111: 2, 0x112: 4, 0x113: 8, 0x114: 16}

var axes = map[uint16]int{0: 0, 1: 1, 8: 2, 6: 3}

var descriptors = []struct {
	id         uint16
	name, data string
}{
	{keyboardID, "PC keyboard", "05010906a101050719e029e71500250175019508810275089501810119002aff00150026ff00750895068100c0"},
	{mouseID, "PC mouse", "05010902a1010901a1000509190129051500250195057501810295017503810105010930093116018026ff7f" +
		"75109502810609381581257f750895018106050c0a380295018106c0c0"},
	{mediaID, "PC media keys", "050c0901a101150026ff0319002aff03751095018100c0"},
}
