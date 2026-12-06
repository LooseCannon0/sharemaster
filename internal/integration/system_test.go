//go:build integration

// Package integration runs sharemaster's system commands against a real
// Ubuntu machine. Run it as root in a throwaway container or VM only:
//
//	go test -c -tags integration -o sm-integration.test ./internal/integration
//	sudo ./sm-integration.test -test.v
package integration

import (
	"os"
	"testing"

	"github.com/LooseCannon0/sharemaster/internal/accounts"
	"github.com/LooseCannon0/sharemaster/internal/services"
	"github.com/LooseCannon0/sharemaster/internal/sysops"
)

var run = sysops.Exec{}

func state(t *testing.T, pkg string) services.Status {
	t.Helper()
	st, err := services.Query(run)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	for _, s := range st {
		if s.Package == pkg {
			return s
		}
	}
	t.Fatalf("no %s", pkg)
	return services.Status{}
}

func TestServiceControl(t *testing.T) {
	smb, _ := services.Find("samba")
	if s := state(t, "samba"); !s.Installed || !s.Running() || s.Boot != "enabled" {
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
		if err := services.Control(run, smb, st.v); err != nil {
			t.Fatalf("%s: %v", st.v, err)
		}
		if s := state(t, "samba"); !st.check(s) {
			t.Fatalf("after %s: %+v", st.v, s)
		}
	}
	rpc, _ := services.Find("rpcbind")
	for _, v := range []services.Verb{services.Stop, services.Start} {
		if err := services.Control(run, rpc, v); err != nil {
			t.Fatalf("rpcbind %s: %v", v, err)
		}
	}
	if s := state(t, "rpcbind"); !s.Running() {
		t.Fatalf("rpcbind: %+v", s)
	}
}

func TestInstall(t *testing.T) {
	if os.Getenv("SM_TEST_INSTALL") == "" {
		t.Skip("set SM_TEST_INSTALL=1 to remove and reinstall nfs-kernel-server")
	}
	if _, err := run.Run("", "env", "DEBIAN_FRONTEND=noninteractive", "apt-get", "remove", "-y", "-q", "nfs-kernel-server"); err != nil {
		t.Fatal(err)
	}
	if s := state(t, "nfs-kernel-server"); s.Installed {
		t.Fatalf("still installed: %+v", s)
	}
	if err := services.Install(run, "nfs-kernel-server"); err != nil {
		t.Fatal(err)
	}
	if s := state(t, "nfs-kernel-server"); !s.Installed {
		t.Fatalf("not installed: %+v", s)
	}
	if _, err := os.Stat("/etc/exports"); err != nil {
		t.Fatal(err)
	}
}

func TestSambaUserLifecycle(t *testing.T) {
	db, _ := accounts.Load(accounts.DefaultPasswd, accounts.DefaultGroup)
	id, _ := db.FreeID()
	run.Run("", "groupadd", "--gid", "1777", "--", "smtestgrp")
	steps := []sysops.Action{
		sysops.CreateUser{Name: "smtest", UID: id, Groups: []string{"smtestgrp"}},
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
