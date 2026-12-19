package level

import (
	"dst-admin-go/internal/service/levelConfig"
	"os"
	"path/filepath"
	"testing"
)

func TestPreserveMissingLevelFieldsRestoresServerIniAndOverride(t *testing.T) {
	dir := t.TempDir()
	serverIni := `[NETWORK]
server_port = 10999

[SHARD]
is_master = true
name = Master
id = 1

[ACCOUNT]
encode_user_path = true

[STEAM]
master_server_port = 27016
authentication_port = 8766
`
	override := "return { desc = 'test' }"
	mods := "return { [\"workshop-1\"] = { enabled = true } }"
	if err := os.WriteFile(filepath.Join(dir, "server.ini"), []byte(serverIni), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "leveldataoverride.lua"), []byte(override), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "modoverrides.lua"), []byte(mods), 0644); err != nil {
		t.Fatal(err)
	}

	svc := &LevelService{}
	level := &levelConfig.LevelInfo{Uuid: "Master"}
	svc.preserveMissingLevelFields(dir, level)

	if level.ServerIni.ServerPort != 10999 || !level.ServerIni.IsMaster || level.ServerIni.Name != "Master" ||
		level.ServerIni.Id != 1 || !level.ServerIni.EncodeUserPath ||
		level.ServerIni.AuthenticationPort != 8766 || level.ServerIni.MasterServerPort != 27016 {
		t.Fatalf("unexpected preserved server_ini: %+v", level.ServerIni)
	}
	if level.Leveldataoverride != override {
		t.Fatalf("leveldataoverride not preserved: %q", level.Leveldataoverride)
	}
	if level.Modoverrides != mods {
		t.Fatalf("modoverrides not preserved: %q", level.Modoverrides)
	}
}

func TestPreserveMissingLevelFieldsFallsBackToDefaultMasterIni(t *testing.T) {
	dir := t.TempDir()
	svc := &LevelService{}
	level := &levelConfig.LevelInfo{Uuid: "Master"}
	svc.preserveMissingLevelFields(dir, level)

	if level.ServerIni.ServerPort != 10999 || !level.ServerIni.IsMaster || !level.ServerIni.EncodeUserPath || level.ServerIni.Name != "Master" {
		t.Fatalf("unexpected default server_ini: %+v", level.ServerIni)
	}
}

func TestPreserveMissingLevelFieldsKeepsExplicitServerIni(t *testing.T) {
	dir := t.TempDir()
	svc := &LevelService{}
	incoming := levelConfig.ServerIni{
		ServerPort:         11000,
		IsMaster:           true,
		Name:               "Master",
		Id:                 1,
		EncodeUserPath:     true,
		AuthenticationPort: 8766,
		MasterServerPort:   27016,
	}
	level := &levelConfig.LevelInfo{Uuid: "Master", ServerIni: incoming, Leveldataoverride: "return {}", Modoverrides: "return {}"}
	svc.preserveMissingLevelFields(dir, level)

	if level.ServerIni != incoming {
		t.Fatalf("explicit server_ini was modified: %+v", level.ServerIni)
	}
}
