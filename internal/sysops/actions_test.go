package sysops

import (
	"errors"
	"slices"
	"strings"
	"testing"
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
		{CreateUser{Name: "alice"},
			[]string{"useradd --no-create-home --shell /usr/sbin/nologin -- alice"}},
		{CreateUser{Name: "alice", Groups: []string{"family", "users"}},
			[]string{"useradd --no-create-home --shell /usr/sbin/nologin --groups family,users -- alice"}},
		{CreateUser{Name: "nas", UID: 1001},
			[]string{"groupadd --gid 1001 -- nas",
				"useradd --no-create-home --shell /usr/sbin/nologin --uid 1001 --gid 1001 -- nas"}},
		{CreateUser{Name: "nas", UID: 1001, Group: "media"},
			[]string{"useradd --no-create-home --shell /usr/sbin/nologin --uid 1001 --gid media -- nas"}},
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

func TestCreateUserCheck(t *testing.T) {
	for _, a := range []CreateUser{{Name: "Bad"}, {Name: "-x"}, {Name: "a", Group: "g"},
		{Name: "a", Groups: []string{"bad group"}}} {
		if a.Check() == nil {
			t.Errorf("%+v should be invalid", a)
		}
	}
	for _, a := range []CreateUser{{Name: "nas"}, {Name: "nas", UID: 1001, Group: "users"}} {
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
