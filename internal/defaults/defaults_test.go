package defaults

import (
	"strings"
	"testing"

	"github.com/LooseCannon0/sharemaster/internal/exports"
	"github.com/LooseCannon0/sharemaster/internal/sambaconf"
)

func TestNFSPresets(t *testing.T) {
	base := exports.Simple{Path: "/srv/m", Clients: []string{"10.0.0.0/8"}, Async: true,
		Squash: exports.SquashAll, AnonUID: "1", Other: []string{"fsid=1"}}
	cases := map[Preset]string{
		General: "/srv/m 10.0.0.0/8(rw,sync,root_squash,no_subtree_check,secure)",
		Media:   "/srv/m 10.0.0.0/8(ro,sync,root_squash,no_subtree_check,secure)",
	}
	for p, want := range cases {
		got := exports.Format(NFS(p, base).Export())
		if got != want {
			t.Errorf("%s: got %s want %s", p, got, want)
		}
		if errs := exports.Check(NFS(p, base).Export()); len(errs) != 0 {
			t.Errorf("%s preset fails its own checks: %v", p, errs)
		}
	}
	if base.Other[0] != "fsid=1" {
		t.Error("preset modified its input")
	}
}

func TestSambaPresets(t *testing.T) {
	base := sambaconf.Share{Name: "m", Path: "/srv/m", ValidUsers: "@family", WriteList: "alice", GuestOK: true}
	g := Samba(General, base)
	if g.ReadOnly || !g.Browseable || g.GuestOK || g.CreateMask != "0664" || g.DirectoryMask != "2775" {
		t.Errorf("general: %+v", g)
	}
	m := Samba(Media, base)
	if !m.ReadOnly || m.WriteList != "alice" || m.ValidUsers != "@family" || m.Name != "m" {
		t.Errorf("media: %+v", m)
	}
}

func TestPresetSharesPassTestparmShape(t *testing.T) {
	c := sambaconf.Parse("[global]\n   workgroup = WORKGROUP\n")
	s := NewShare()
	s.Name, s.Path, s.ValidUsers = "docs", "/srv/docs", "alice"
	if err := c.PutShare("", s); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"read only = no", "guest ok = no", "create mask = 0664", "directory mask = 2775"} {
		if !strings.Contains(c.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
}
