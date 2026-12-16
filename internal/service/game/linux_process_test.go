package game

import (
	"reflect"
	"testing"

	"dst-admin-go/internal/service/dstConfig"
)

func TestLaunchTargetModes(t *testing.T) {
	tests := []struct {
		bin     int
		wantDir string
		wantExe string
		wantPre []string
	}{
		{bin: 32, wantDir: "bin", wantExe: "./dontstarve_dedicated_server_nullrenderer"},
		{bin: 64, wantDir: "bin64", wantExe: "./dontstarve_dedicated_server_nullrenderer_x64"},
		{bin: dstConfig.BinLuaJITX86, wantDir: "bin", wantExe: "./dontstarve_dedicated_server_nullrenderer_luajit"},
		{bin: dstConfig.BaseBin(dstConfig.BinLuaJITX64), wantDir: "bin64", wantExe: "./dontstarve_dedicated_server_nullrenderer_x64_luajit"},
		{bin: dstConfig.BaseBin(dstConfig.BinLuaJITWithPatch), wantDir: "bin64", wantExe: "./dontstarve_dedicated_server_nullrenderer_x64_luajit"},
		{bin: dstConfig.BinBox86, wantDir: "bin64", wantExe: "./dontstarve_dedicated_server_nullrenderer_x64", wantPre: []string{"box86"}},
		{bin: dstConfig.BinArm64, wantDir: "bin64", wantExe: "./dontstarve_dedicated_server_nullrenderer_x64", wantPre: []string{"box64"}},
	}
	for _, tt := range tests {
		dir, exe, pre := launchTarget(tt.bin)
		if dir != tt.wantDir || exe != tt.wantExe || !reflect.DeepEqual(pre, tt.wantPre) {
			t.Fatalf("launchTarget(%d) = %q %q %v; want %q %q %v", tt.bin, dir, exe, pre, tt.wantDir, tt.wantExe, tt.wantPre)
		}
	}
}
