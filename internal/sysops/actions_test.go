package sysops

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/LooseCannon0/sharemaster/internal/platform"
)

func run(t *testing.T, a Action, fail func(Call) error) ([]string, []Call, error) {
	t.Helper()
	r := &Recorder{Fail: fail}
	err := a.Run(r)
	return r.Commands(), r.Calls, err
}

func TestCreateUser(t *testing.T) {
	cases := []struct {
		a    CreateUser
		want []string
	}{
		{CreateUser{Name: "alice", UID: 1002, Groups: []string{"family", "users"}},
			[]string{"groupadd --gid 1002 -- alice",
				"useradd --no-create-home --shell /usr/sbin/nologin --uid 1002 --gid 1002 --groups family,users -- alice"}},
		{CreateUser{Name: "nas", UID: 1001},
			[]string{"groupadd --gid 1001 -- nas",
				"useradd --no-create-home --shell /usr/sbin/nologin --uid 1001 --gid 1001 -- nas"}},
		{CreateUser{Name: "nas", UID: 1001, Group: "media"},
			[]string{"useradd --no-create-home --shell /usr/sbin/nologin --uid 1001 --gid media -- nas"}},
		// Alpine: busybox. Commands checked on Alpine 3.22 and 3.25.
		{CreateUser{Name: "alice", UID: 1002, Groups: []string{"family", "users"}, Family: platform.Alpine},
			[]string{"addgroup -g 1002 -- alice",
				"adduser -D -H -s /sbin/nologin -u 1002 -G alice -- alice",
				"addgroup -- alice family",
				"addgroup -- alice users"}},
		{CreateUser{Name: "nas", UID: 1001, Group: "media", Family: platform.Alpine},
			[]string{"adduser -D -H -s /sbin/nologin -u 1001 -G media -- nas"}},
	}
	for _, c := range cases {
		got, _, err := run(t, c.a, nil)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%+v:\n got %q %v\nwant %q", c.a, got, err, c.want)
		}
	}
}

func TestCreateUserRemovesNewGroupOnFailure(t *testing.T) {
	got, _, err := run(t, CreateUser{Name: "nas", UID: 1001}, func(c Call) error {
		if c.Name == "useradd" {
			return errors.New("UID 1001 is not unique")
		}
		return nil
	})
	if err == nil || got[len(got)-1] != "groupdel -- nas" {
		t.Fatalf("got %q %v", got, err)
	}
}

func TestCreateUserBusyboxCleanup(t *testing.T) {
	failOn := func(name string, arg string) func(Call) error {
		return func(c Call) error {
			if c.Name == name && slices.Contains(c.Args, arg) {
				return errors.New("failed")
			}
			return nil
		}
	}
	// adduser fails: remove the new group.
	got, _, err := run(t, CreateUser{Name: "nas", UID: 1001, Family: platform.Alpine}, failOn("adduser", "nas"))
	if err == nil || got[len(got)-1] != "delgroup -- nas" {
		t.Fatalf("got %q %v", got, err)
	}
	// A supplementary group fails: deluser removes the user and its new group.
	got, _, err = run(t, CreateUser{Name: "nas", UID: 1001, Groups: []string{"gone"}, Family: platform.Alpine},
		failOn("addgroup", "gone"))
	if err == nil || got[len(got)-1] != "deluser nas" {
		t.Fatalf("got %q %v", got, err)
	}
	// ... but not when the primary group existed before: deluser would delete it.
	got, _, err = run(t, CreateUser{Name: "nas", UID: 1001, Group: "nas", Groups: []string{"gone"}, Family: platform.Alpine},
		failOn("addgroup", "gone"))
	if err == nil || slices.Contains(got, "deluser nas") {
		t.Fatalf("got %q %v", got, err)
	}
}

func TestCreateUserCheck(t *testing.T) {
	for _, a := range []CreateUser{{Name: "Bad", UID: 1001}, {Name: "-x", UID: 1001}, {Name: "a"},
		{Name: "a", UID: 1001, Groups: []string{"bad group"}}} {
		if a.Check() == nil {
			t.Errorf("%+v should be invalid", a)
		}
	}
	for _, a := range []CreateUser{{Name: "nas", UID: 1001}, {Name: "nas", UID: 1001, Group: "users"}} {
		if err := a.Check(); err != nil {
			t.Errorf("%+v: %v", a, err)
		}
	}
}

func TestDescribeNeverShowsPassword(t *testing.T) {
	a := SambaPassword{Name: "nas", Password: "hunter22"}
	if strings.Contains(a.Describe(), "hunter22") {
		t.Fatal("password in description")
	}
	got, calls, err := run(t, a, nil)
	if err != nil || !slices.Equal(got, []string{"smbpasswd -s -a -- nas"}) {
		t.Fatalf("got %q %v", got, err)
	}
	if calls[0].Stdin != "hunter22\nhunter22\n" {
		t.Fatalf("stdin = %q", calls[0].Stdin)
	}
	if _, _, err := run(t, SambaPassword{Name: "nas", Password: "a\nb"}, nil); err == nil {
		t.Fatal("newline in password must be refused")
	}
	if a.Phase() != After {
		t.Fatal("Samba passwords are set after the config is live")
	}
}

func TestSetOwner(t *testing.T) {
	got, _, err := run(t, SetOwner{Path: "/srv/media", Owner: "nas", Group: "nas", Mode: "2775"}, nil)
	want := []string{"chown -R -- nas:nas /srv/media", "chmod -- 2775 /srv/media"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %q %v", got, err)
	}
	if (SetOwner{Path: "/srv", Owner: "nas"}).Check() == nil {
		t.Fatal("group is required")
	}
}

func TestSambaEnableDelete(t *testing.T) {
	for a, want := range map[Action]string{
		SambaEnable{Name: "bob", Enable: true}: "smbpasswd -e -- bob",
		SambaEnable{Name: "bob"}:               "smbpasswd -d -- bob",
		SambaDelete{Name: "bob"}:               "smbpasswd -x -- bob",
	} {
		got, _, err := run(t, a, nil)
		if err != nil || len(got) != 1 || got[0] != want || a.Phase() != After {
			t.Errorf("%s: got %q %v", a.Describe(), got, err)
		}
	}
}
