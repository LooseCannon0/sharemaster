package services

import (
	"testing"

	"github.com/LooseCannon0/sharemaster/internal/sysops"
)

// Real output from Ubuntu 24.04 (26.04 is the same; key order can differ).
const showOut = `Id=smbd.service
Description=Samba SMB Daemon
LoadState=loaded
ActiveState=active
SubState=running
UnitFileState=enabled

Id=nfs-server.service
ActiveState=failed
SubState=failed
UnitFileState=enabled

Id=rpcbind.service
SubState=dead
ActiveState=inactive
UnitFileState=disabled
`

func TestParse(t *testing.T) {
	p := ParseShow(showOut)
	if p["smbd.service"]["SubState"] != "running" || p["rpcbind.service"]["ActiveState"] != "inactive" {
		t.Fatalf("%v", p)
	}
	d := ParseDpkg("nfs-kernel-server ii \nsamba rc \n")
	if !d["nfs-kernel-server"] || d["samba"] || d["rpcbind"] {
		t.Fatalf("%v", d)
	}
}

type fake struct{ rec sysops.Recorder }

func (f *fake) Run(stdin, name string, args ...string) (string, error) {
	f.rec.Run(stdin, name, args...)
	switch name {
	case "dpkg-query":
		return "nfs-kernel-server ii \nrpcbind ii \n", nil
	case "systemctl":
		return showOut, nil
	}
	return "", nil
}

func TestQuery(t *testing.T) {
	st, err := Query(&fake{})
	if err != nil || len(st) != len(List) {
		t.Fatal(err)
	}
	want := map[string]string{"NFS server": "failed", "rpcbind": "stopped", "Samba": "not installed"}
	for _, s := range st {
		if s.State() != want[s.Name] {
			t.Errorf("%s: %s", s.Name, s.State())
		}
	}
}

func TestControlAndInstall(t *testing.T) {
	f := &fake{}
	rpc, _ := Find("rpcbind")
	Control(f, rpc, Stop)
	Install(f, "samba")
	want := []string{"systemctl stop rpcbind.socket rpcbind.service", "apt-get update -q",
		"env DEBIAN_FRONTEND=noninteractive apt-get install -y -q -o DPkg::Lock::Timeout=300 samba"}
	got := f.rec.Commands()
	if len(got) != len(want) {
		t.Fatalf("%q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %q, want %q", i, got[i], want[i])
		}
	}
}
