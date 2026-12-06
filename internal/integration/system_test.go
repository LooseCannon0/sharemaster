//go:build integration

// Package integration runs sharemaster's system commands against a real
// Ubuntu or Alpine machine. Run it as root in a throwaway container or VM
// only (Samba must be installed, running and enabled at boot):
//
//	go test -c -tags integration -o sm-integration.test ./internal/integration
//	sudo ./sm-integration.test -test.v
package integration

import (
	"os"
	"testing"

	"github.com/LooseCannon0/sharemaster/internal/accounts"
	"github.com/LooseCannon0/sharemaster/internal/platform"
	"github.com/LooseCannon0/sharemaster/internal/services"
	"github.com/LooseCannon0/sharemaster/internal/sysops"
)

var (
	run    = sysops.Exec{}
	family = detect()
	mgr    = services.Manager{Family: family, Run: run}
)

func detect() platform.Family {
	d, _ := platform.LoadOSRelease(platform.DefaultOSReleasePath)
	r, ok := d.Release()
	if !ok {
		panic("unsupported system: " + d.Label())
	}
	return r.Family
}

func state(t *testing.T, k services.Key) services.Status {
	t.Helper()
	st, err := mgr.Query()
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	for _, s := range st {
		if s.Key == k {
			return s
		}
	}
	t.Fatalf("no %s", k)
	return services.Status{}
}

func TestServiceControl(t *testing.T) {
	if s := state(t, services.Samba); !s.Installed || !s.Running() || s.Boot != "enabled" {
		t.Fatalf("expected running and enabled: %+v", s)
	}
	steps := []struct {
		v     services.Verb
		check func(services.Status) bool
	}{
		{services.Stop, func(s services.Status) bool { return s.State() == "stopped" }},
		{services.Start, services.Status.Running},
		{services.Disable, func(s services.Status) bool { return s.Boot == "disabled" }},
		{services.Enable, func(s services.Status) bool { return s.Boot == "enabled" }},
		{services.Restart, services.Status.Running},
	}
	for _, st := range steps {
		if err := mgr.Control(state(t, services.Samba), st.v); err != nil {
			t.Fatalf("%s: %v", st.v, err)
		}
		if s := state(t, services.Samba); !st.check(s) {
			t.Fatalf("after %s: %+v", st.v, s)
		}
	}
	for _, v := range []services.Verb{services.Stop, services.Start} {
		if err := mgr.Control(state(t, services.RPCBind), v); err != nil {
			t.Fatalf("rpcbind %s: %v", v, err)
		}
	}
	if s := state(t, services.RPCBind); !s.Running() {
		t.Fatalf("rpcbind: %+v", s)
	}
}

// Disabling a service that an admin put in another runlevel removes it from
// that runlevel too (OpenRC only).
func TestDisableOtherRunlevel(t *testing.T) {
	if family != platform.Alpine {
		t.Skip("OpenRC only")
	}
	if _, err := run.Run("", "rc-update", "add", "rpcbind", "boot"); err != nil {
		t.Fatal(err)
	}
	if s := state(t, services.RPCBind); s.Boot != "enabled" {
		t.Fatalf("%+v", s)
	}
	if err := mgr.Control(state(t, services.RPCBind), services.Disable); err != nil {
		t.Fatal(err)
	}
	if s := state(t, services.RPCBind); s.Boot != "disabled" {
		t.Fatalf("%+v", s)
	}
}

// TestInstall removes and reinstalls a package. Ubuntu uses the NFS server
// (its start failing in a container does not fail apt). Alpine uses Samba:
// Install also starts the service there, and the NFS server cannot start in
// a container.
func TestInstall(t *testing.T) {
	if os.Getenv("SM_TEST_INSTALL") == "" {
		t.Skip("set SM_TEST_INSTALL=1 to remove and reinstall a package")
	}
	k, remove, file := services.NFS, []string{"env", "DEBIAN_FRONTEND=noninteractive", "apt-get", "remove", "-y", "-q", "nfs-kernel-server"}, "/etc/exports"
	if family == platform.Alpine {
		k, remove, file = services.Samba, []string{"apk", "del", "samba"}, "/etc/samba/smb.conf"
	}
	if _, err := run.Run("", remove[0], remove[1:]...); err != nil {
		t.Fatal(err)
	}
	if s := state(t, k); s.Installed {
		t.Fatalf("still installed: %+v", s)
	}
	if err := mgr.Install(k); err != nil {
		t.Fatal(err)
	}
	s := state(t, k)
	if !s.Installed {
		t.Fatalf("not installed: %+v", s)
	}
	if family == platform.Alpine && (!s.Running() || s.Boot != "enabled") {
		t.Fatalf("should be started and enabled: %+v", s)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
}

func TestSambaUserLifecycle(t *testing.T) {
	db, _ := accounts.Load(accounts.DefaultPasswd, accounts.DefaultGroup)
	id, _ := db.FreeID()
	if family == platform.Alpine {
		run.Run("", "addgroup", "-g", "1777", "--", "smtestgrp")
	} else {
		run.Run("", "groupadd", "--gid", "1777", "--", "smtestgrp")
	}
	steps := []sysops.Action{
		sysops.CreateUser{Name: "smtest", UID: id, Groups: []string{"smtestgrp"}, Family: family},
		sysops.SambaPassword{Name: "smtest", Password: "Pass word 1"},
		sysops.SambaEnable{Name: "smtest", Enable: false},
	}
	for _, a := range steps {
		if err := a.Run(run); err != nil {
			t.Fatalf("%s: %v", a.Describe(), err)
		}
	}
	users, err := accounts.SambaUsers(run)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, u := range users {
		if u.Name == "smtest" {
			found = true
			if !u.Disabled {
				t.Fatal("should be disabled")
			}
		}
	}
	if !found {
		t.Fatalf("smtest not listed: %+v", users)
	}
	out, _ := run.Run("", "id", "smtest")
	t.Log(out)
	db, _ = accounts.Load(accounts.DefaultPasswd, accounts.DefaultGroup)
	if u, ok := db.User("smtest"); !ok || u.UID != id || u.GID != id {
		t.Fatalf("passwd entry %+v", u)
	}
	if g, _ := db.Group("smtestgrp"); len(g.Members) != 1 || g.Members[0] != "smtest" {
		t.Fatalf("group members %+v", g)
	}
	for _, a := range []sysops.Action{sysops.SambaEnable{Name: "smtest", Enable: true}, sysops.SambaDelete{Name: "smtest"}} {
		if err := a.Run(run); err != nil {
			t.Fatalf("%s: %v", a.Describe(), err)
		}
	}
	users, _ = accounts.SambaUsers(run)
	for _, u := range users {
		if u.Name == "smtest" {
			t.Fatal("still a Samba user after delete")
		}
	}
	if _, ok := db.User("smtest"); !ok {
		t.Fatal("Linux account must be kept")
	}
	// A wrong user name fails cleanly.
	if err := (sysops.SambaDelete{Name: "nosuchuser"}).Run(run); err == nil {
		t.Fatal("deleting a missing user should fail")
	}
}
