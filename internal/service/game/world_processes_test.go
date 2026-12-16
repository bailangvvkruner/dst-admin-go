package game

import "testing"

func TestIsDstNullRendererProcess(t *testing.T) {
	for _, name := range []string{
		"dontstarve_dedicated_server_nullrenderer",
		"dontstarve_dedicated_server_nullrenderer_1",
		"dontstarve_dedicated_server_nullrenderer_x64",
		"dontstarve_dedicated_server_nullrenderer_x64_luajit",
		"dontstarve_dedicated_server_nullrenderer_x64_1",
	} {
		if !isDstNullRendererProcess(name) {
			t.Fatalf("expected %q to match", name)
		}
	}
	for _, name := range []string{"box86", "dontstarve_steam_x64", "screen"} {
		if isDstNullRendererProcess(name) {
			t.Fatalf("expected %q not to match", name)
		}
	}
}
