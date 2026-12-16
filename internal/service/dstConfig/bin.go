package dstConfig

const (
	Bin32              = 32
	Bin64              = 64
	BinBox86           = 86
	BinLuaJITX64       = 100 // historical "luajit" value, 64-bit LuaJIT
	BinLuaJITX86       = 132 // 32-bit LuaJIT
	Bin64WithPatch     = 164
	BinLuaJITWithPatch = 200
	BinArm64           = 2664
)

func PerformancePatchEnabled(bin int) bool { return bin == Bin64WithPatch || bin == BinLuaJITWithPatch }

func BaseBin(bin int) int {
	switch bin {
	case Bin64WithPatch:
		return Bin64
	case BinLuaJITWithPatch:
		return BinLuaJITX64
	default:
		return bin
	}
}

func IsSupportedBin(bin int) bool {
	switch bin {
	case Bin32, Bin64, BinBox86, BinLuaJITX86, BinLuaJITX64, Bin64WithPatch, BinLuaJITWithPatch, BinArm64:
		return true
	default:
		return false
	}
}

func IsLuaJIT(bin int) bool {
	return bin == BinLuaJITX86 || bin == BinLuaJITX64 || bin == BinLuaJITWithPatch
}

// LuaJITArch returns "32" or "64" for a LuaJIT startup mode.
func LuaJITArch(bin int) (string, bool) {
	switch bin {
	case BinLuaJITX86:
		return "32", true
	case BinLuaJITX64, BinLuaJITWithPatch:
		return "64", true
	default:
		return "", false
	}
}

// ArchForBin returns the DST server architecture ("32" or "64") used by bin.
func ArchForBin(bin int) string {
	switch BaseBin(bin) {
	case BinLuaJITX86, Bin32, BinBox86:
		return "32"
	default:
		return "64"
	}
}

func LuaJITBinForArch(arch string) (int, bool) {
	switch arch {
	case "32", "x86", "x86_32", "386", "i386":
		return BinLuaJITX86, true
	case "64", "x64", "x86_64", "amd64":
		return BinLuaJITX64, true
	default:
		return 0, false
	}
}

func BinName(bin int) string {
	switch bin {
	case Bin32:
		return "32位"
	case Bin64:
		return "64位"
	case BinBox86:
		return "box86"
	case BinLuaJITX86:
		return "luajitx86"
	case BinLuaJITX64:
		return "luajitx64"
	case Bin64WithPatch:
		return "64位+性能补丁"
	case BinLuaJITWithPatch:
		return "LuaJIT x64+性能补丁"
	case BinArm64:
		return "arm64"
	default:
		return "unknown"
	}
}
