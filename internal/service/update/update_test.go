package update

import (
	"strings"
	"testing"

	"dst-admin-go/internal/service/dstConfig"
)

func TestGetBaseUpdateCmdPutsForceInstallDirBeforeLogin(t *testing.T) {
	cmd := GetBaseUpdateCmd(dstConfig.DstConfig{
		Steamcmd:          "/app/steamcmd",
		Force_install_dir: "/app/dst-dedicated-server",
		Bin:               32,
	})
	force := strings.Index(cmd, "+force_install_dir /app/dst-dedicated-server")
	login := strings.Index(cmd, "+login anonymous")
	if force < 0 || login < 0 {
		t.Fatalf("missing steamcmd arguments: %q", cmd)
	}
	if force > login {
		t.Fatalf("+force_install_dir must precede +login: %q", cmd)
	}
	if !strings.Contains(cmd, "+app_update 343050 validate +quit") {
		t.Fatalf("missing app_update arguments: %q", cmd)
	}
}
