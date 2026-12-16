package dstConfig

import "testing"

func TestParseDstConfigHandlesEqualsAndExactKeys(t *testing.T) {
	data := []string{
		"steamcmd=/opt/steamcmd",
		"force_install_dir=/data/steamcmd=dst",
		"foo=steamcmd=/should-not-override",
		"cluster=MyDediServer\r",
		"bin=32",
		"beta=0",
		"conf_dir=DoNotStarveTogether",
	}
	got := parseDstConfig(data)
	if got.Steamcmd != "/opt/steamcmd" {
		t.Fatalf("Steamcmd = %q", got.Steamcmd)
	}
	if got.Force_install_dir != "/data/steamcmd=dst" {
		t.Fatalf("Force_install_dir = %q", got.Force_install_dir)
	}
	if got.Cluster != "MyDediServer" {
		t.Fatalf("Cluster = %q", got.Cluster)
	}
	if got.Bin != 32 || got.Beta != 0 {
		t.Fatalf("Bin=%d Beta=%d", got.Bin, got.Beta)
	}
	if got.Conf_dir != "DoNotStarveTogether" {
		t.Fatalf("Conf_dir = %q", got.Conf_dir)
	}
}
