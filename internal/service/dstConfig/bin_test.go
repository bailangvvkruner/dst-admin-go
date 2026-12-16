package dstConfig

import "testing"

func TestBinModes(t *testing.T) {
	if BaseBin(Bin64WithPatch) != Bin64 {
		t.Fatalf("BaseBin(%d) = %d", Bin64WithPatch, BaseBin(Bin64WithPatch))
	}
	if BaseBin(BinLuaJITWithPatch) != BinLuaJITX64 {
		t.Fatalf("BaseBin(%d) = %d", BinLuaJITWithPatch, BaseBin(BinLuaJITWithPatch))
	}
	if BaseBin(BinLuaJITX86) != BinLuaJITX86 {
		t.Fatalf("BaseBin(%d) = %d", BinLuaJITX86, BaseBin(BinLuaJITX86))
	}
	if !IsSupportedBin(BinLuaJITX86) || !IsSupportedBin(BinLuaJITX64) || IsSupportedBin(12345) {
		t.Fatal("unexpected supported bin result")
	}
	if !IsLuaJIT(BinLuaJITX86) || !IsLuaJIT(BinLuaJITX64) || !IsLuaJIT(BinLuaJITWithPatch) || IsLuaJIT(Bin32) || IsLuaJIT(Bin64) {
		t.Fatal("unexpected IsLuaJIT result")
	}
	if arch, ok := LuaJITArch(BinLuaJITX86); !ok || arch != "32" {
		t.Fatalf("LuaJITArch(BinLuaJITX86) = %q, %v", arch, ok)
	}
	if arch, ok := LuaJITArch(BinLuaJITX64); !ok || arch != "64" {
		t.Fatalf("LuaJITArch(BinLuaJITX64) = %q, %v", arch, ok)
	}
	if arch, ok := LuaJITArch(BinLuaJITWithPatch); !ok || arch != "64" {
		t.Fatalf("LuaJITArch(BinLuaJITWithPatch) = %q, %v", arch, ok)
	}
	if _, ok := LuaJITArch(Bin32); ok {
		t.Fatal("stock bin must not be LuaJIT")
	}
	if ArchForBin(Bin32) != "32" || ArchForBin(BinLuaJITX86) != "32" || ArchForBin(Bin64) != "64" || ArchForBin(BinLuaJITX64) != "64" || ArchForBin(BinLuaJITWithPatch) != "64" {
		t.Fatal("unexpected ArchForBin result")
	}
}
