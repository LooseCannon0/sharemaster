package services

import (
	"slices"
	"strings"
	"testing"

	"github.com/LooseCannon0/sharemaster/internal/platform"
	"github.com/LooseCannon0/sharemaster/internal/sysops"
)

// Real output from Ubuntu 24.04 (26.04 is the same; key order can differ).
const showOut = `Id=smbd.service
Description=Samba SMB Daemon
LoadState=loaded
ActiveState=active
UnitFileState=enabled

Id=nfs-server.service
ActiveState=failed
UnitFileState=enabled

Id=rpcbind.service
ActiveState=inactive
UnitFileState=disabled
`

// Real output from Alpine 3.25 (cut down); the first rc-status call after
// boot also prints the dependency cache line.
const rcStatusOut = ` * Caching service dependencies ... [ ok ]
 user                                                              [  stopped  ]
 rpcbind                                                           [  started  ]
 rpc.statd                                                         [  started  ]
 networking                                                        [  started  ]
 samba                                                             [  crashed  ]
 nfs                                                               [  stopped  ]
`

const rcUpdateOut = `                  backlight |
                        nfs |
                    rpcbind |
                      samba | boot default
               save-keymaps |
`

func TestParse(t *testing.T) {
	p := ParseShow(showOut)
	if p["smbd.service"]["ActiveState"] != "active" || p["rpcbind.service"]["ActiveState"] != "inactive" {
		t.Fatalf("%v", p)
	}
	d := ParseDpkg("nfs-kernel-server ii \nsamba rc \n")
	if !d["nfs-kernel-server"] || d["samba"] || d["rpcbind"] {
		t.Fatalf("%v", d)
	}
	s := ParseRCStatus(rcStatusOut)
	if len(s) != 6 || s["rpcbind"] != "started" || s["samba"] != "crashed" || s["nfs"] != "stopped" {
		t.Fatalf("%v", s)
	}
	u := ParseRCUpdate(rcUpdateOut)
	if len(u) != 5 || len(u["nfs"]) != 0 || !slices.Equal(u["samba"], []string{"boot", "default"}) {
		t.Fatalf("%v", u)
	}
}

// fake answers the queries like a system with everything but one package
// installed, and records every command.
type fake struct {
	rec sysops.Recorder
}

func (f *fake) Run(stdin, name string, args ...string) (string, error) {
	f.rec.Run(stdin, name, args...)
	switch name {
	case "dpkg-query":
		return "nfs-kernel-server ii \nrpcbind ii \n", nil
	case "systemctl":
		return showOut, nil
	case "apk":
		return "nfs-utils\nsamba\n", nil
	case "rc-status":
		return rcStatusOut, nil
	case "rc-update":
		return rcUpdateOut, nil
	}
	return "", nil
}

func TestQuery(t *testing.T) {
	for _, tc := range []struct {
		family platform.Family
		want   map[Key]string
		boot   map[Key]string
	}{
		{platform.Ubuntu,
			map[Key]string{NFS: "failed", RPCBind: "stopped", Samba: "not installed"},
			map[Key]string{NFS: "enabled", RPCBind: "disabled"}},
		{platform.Alpine,
			map[Key]string{NFS: "stopped", RPCBind: "not installed", Samba: "failed"},
			map[Key]string{NFS: "disabled", Samba: "enabled"}},
	} {
		m := Manager{Family: tc.family, Run: &fake{}}
		st, err := m.Query()
		if err != nil || len(st) != 3 {
			t.Fatal(tc.family, err)
		}
		for _, s := range st {
			if s.State() != tc.want[s.Key] {
				t.Errorf("%s %s: %s", tc.family, s.Name, s.State())
			}
			if b, ok := tc.boot[s.Key]; ok && s.Boot != b {
				t.Errorf("%s %s boot: %s", tc.family, s.Name, s.Boot)
			}
		}
	}
}

func TestControlAndInstall(t *testing.T) {
	cases := []struct {
		family platform.Family
		want   []string
	}{
		{platform.Ubuntu, []string{
			"systemctl stop rpcbind.socket rpcbind.service",
			"systemctl disable smbd.service",
			"apt-get update -q",
			"env DEBIAN_FRONTEND=noninteractive apt-get install -y -q -o DPkg::Lock::Timeout=300 samba",
		}},
		{platform.Alpine, []string{
			"rc-service rpcbind stop",
			"rc-update del samba boot default",
			"apk add --update-cache --wait 300 samba",
			"rc-update add samba default",
			"rc-service samba start",
		}},
	}
	for _, tc := range cases {
		f := &fake{}
		m := Manager{Family: tc.family, Run: f}
		st, _ := m.Query()
		f.rec.Calls = nil
		byKey := map[Key]Status{}
		for _, s := range st {
			byKey[s.Key] = s
		}
		if err := m.Control(byKey[RPCBind], Stop); err != nil {
			t.Fatal(err)
		}
		if err := m.Control(byKey[Samba], Disable); err != nil {
			t.Fatal(err)
		}
		if err := m.Install(Samba); err != nil {
			t.Fatal(err)
		}
		if got := f.rec.Commands(); !slices.Equal(got, tc.want) {
			t.Errorf("%s:\n got %s\nwant %s", tc.family, strings.Join(got, "\n     "), strings.Join(tc.want, "\n     "))
		}
	}
}

func TestDisableWithoutRunlevelUsesDefault(t *testing.T) {
	m := Manager{Family: platform.Alpine}
	got := m.Commands(Status{Service: m.Find(NFS)}, Disable)
	if len(got) != 1 || strings.Join(got[0], " ") != "rc-update del nfs default" {
		t.Fatal(got)
	}
}
