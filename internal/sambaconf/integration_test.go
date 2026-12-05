//go:build integration

// Integration tests against the real testparm. Run on an Ubuntu machine with
// samba installed:
//
//	go test -tags integration ./internal/sambaconf/
//
// or build once and copy the binary over:
//
//	CGO_ENABLED=0 go test -c -tags integration -o sambaconf.test ./internal/sambaconf/
package sambaconf

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/LooseCannon0/sharemaster/internal/ini"
)

func requireTestparm(t *testing.T) {
	if _, err := exec.LookPath("testparm"); err != nil {
		t.Skip("testparm not installed")
	}
}

func writeTemp(t *testing.T, content string) string {
	p := filepath.Join(t.TempDir(), "smb.conf")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRealTestparm(t *testing.T) {
	requireTestparm(t)
	stock, err := Load(DefaultPath)
	if err != nil {
		t.Fatal(err)
	}

	// The untouched live file must pass.
	if err := Testparm(writeTemp(t, stock.String())); err != nil {
		t.Fatalf("stock smb.conf rejected: %v", err)
	}

	// A file with shares written by PutShare must pass, and testparm must see
	// the same values we wrote.
	c := Parse(stock.String())
	shares := []Share{
		{Name: "media", Path: "/srv/media", Comment: "Media files", Browseable: true,
			ValidUsers: "alice @media", CreateMask: "0664", DirectoryMask: "2775",
			Extra: []ini.Param{{Key: "veto files", Value: "/.DS_Store/"}}},
		{Name: "public stuff", Path: "/srv/public", ReadOnly: true, Browseable: true, GuestOK: true,
			ForceUser: "nobody", ForceGroup: "nogroup"},
	}
	for _, s := range shares {
		if err := c.PutShare("", s); err != nil {
			t.Fatal(err)
		}
	}
	p := writeTemp(t, c.String())
	if err := Testparm(p); err != nil {
		t.Fatalf("generated smb.conf rejected: %v", err)
	}
	for _, check := range []struct{ section, param, want string }{
		{"media", "read only", "No"},
		{"media", "valid users", "alice @media"},
		{"media", "create mask", "0664"},
		{"public stuff", "guest ok", "Yes"},
		{"public stuff", "force user", "nobody"},
	} {
		out, err := exec.Command("testparm", "-s", "--suppress-prompt",
			"--section-name", check.section, "--parameter-name", check.param, p).Output()
		if err != nil {
			t.Fatalf("testparm query %s/%s: %v", check.section, check.param, err)
		}
		if got := string(out); got != check.want+"\n" {
			t.Errorf("%s/%s = %q, want %q", check.section, check.param, got, check.want)
		}
	}

	// Bad input must be rejected.
	var ve *ValidationError
	bad := map[string]Share{
		"unknown parameter": {Name: "x", Path: "/x", Extra: []ini.Param{{Key: "bogus param", Value: "1"}}},
		"bad boolean":       {Name: "x", Path: "/x", Extra: []ini.Param{{Key: "oplocks", Value: "maybe"}}},
	}
	for name, s := range bad {
		c := Parse(stock.String())
		if err := c.PutShare("", s); err != nil {
			t.Fatal(err)
		}
		err := Testparm(writeTemp(t, c.String()))
		if !errors.As(err, &ve) {
			t.Errorf("%s: expected a ValidationError, got %v", name, err)
			continue
		}
		t.Logf("%s rejected with: %v", name, ve.Problems)
	}
}
