package sambaconf

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LooseCannon0/sharemaster/internal/ini"
)

func loadStock(t *testing.T, release string) (*Config, string) {
	t.Helper()
	data, err := os.ReadFile("../devdata/stock/smb.conf.ubuntu" + release)
	if err != nil {
		t.Fatal(err)
	}
	return Parse(string(data)), string(data)
}

func TestStockShares(t *testing.T) {
	for _, rel := range []string{"2404", "2604"} {
		c, orig := loadStock(t, rel)
		if c.String() != orig {
			t.Fatalf("%s: round trip changed the file", rel)
		}
		shares := c.Shares()
		if len(shares) != 2 || shares[0].Name != "printers" || shares[1].Name != "print$" {
			t.Fatalf("%s: shares = %+v", rel, shares)
		}
		for _, s := range shares {
			if !s.System {
				t.Errorf("%s: %s should be a system section", rel, s.Name)
			}
		}
		p := shares[0]
		if p.Path != "/var/tmp" || !p.ReadOnly || p.Browseable || p.GuestOK || p.CreateMask != "0700" {
			t.Errorf("%s: printers parsed wrong: %+v", rel, p)
		}
		if len(p.Extra) != 1 || p.Extra[0].Key != "printable" {
			t.Errorf("%s: printers extra = %+v", rel, p.Extra)
		}
		if v, _ := c.GlobalValue("workgroup"); v != "WORKGROUP" {
			t.Errorf("%s: workgroup = %q", rel, v)
		}
	}
}

func TestSynonymsAndDefaults(t *testing.T) {
	c := Parse(`[a]
   directory = /srv/a
   writable = yes
   public = yes
   browsable = no
[b]
   path = /srv/b
`)
	a, _ := c.Share("A")
	if a.Name != "a" || a.Path != "/srv/a" || a.ReadOnly || !a.GuestOK || a.Browseable {
		t.Errorf("a = %+v", a)
	}
	b, _ := c.Share("b")
	if !b.ReadOnly || !b.Browseable || b.GuestOK {
		t.Errorf("b defaults wrong: %+v", b)
	}
}

func TestLastSynonymWins(t *testing.T) {
	c := Parse("[a]\n read only = yes\n writeable = yes\n")
	if a, _ := c.Share("a"); a.ReadOnly {
		t.Error("writeable = yes after read only = yes should make it writable")
	}
}

func TestPutNewShare(t *testing.T) {
	c, _ := loadStock(t, "2404")
	s := Share{
		Name: "media", Path: "/srv/media", Comment: "Media files",
		Browseable: true, ValidUsers: "alice @media",
		CreateMask: "0664", DirectoryMask: "2775",
		Extra: []ini.Param{{Key: "veto files", Value: "/.DS_Store/"}},
	}
	if err := c.PutShare("", s); err != nil {
		t.Fatal(err)
	}
	out := c.String()
	want := `[media]
   path = /srv/media
   comment = Media files
   read only = no
   browseable = yes
   guest ok = no
   valid users = alice @media
   create mask = 0664
   directory mask = 2775
   veto files = /.DS_Store/
`
	if !strings.HasSuffix(out, "\n\n"+want) {
		t.Fatalf("unexpected output tail:\n%s", out[len(out)-400:])
	}
	got, _ := c.Share("media")
	if got.Path != s.Path || got.ReadOnly || got.ValidUsers != s.ValidUsers || len(got.Extra) != 1 {
		t.Fatalf("read back = %+v", got)
	}
	if err := c.PutShare("", s); err == nil {
		t.Fatal("duplicate share should fail")
	}
}

func TestEditKeepsUnmanagedAndReplacesSynonyms(t *testing.T) {
	in := `[data]
   # hand-written comment
   directory = /old
   writeable = yes
   vfs objects = recycle
   veto files = /x/
`
	c := Parse(in)
	s, _ := c.Share("data")
	s.Path = "/new"
	s.ReadOnly = true
	s.Extra = s.Extra[:1] // keep vfs objects, drop veto files
	if err := c.PutShare("data", s); err != nil {
		t.Fatal(err)
	}
	out := c.String()
	for _, want := range []string{"# hand-written comment", "path = /new", "read only = yes", "vfs objects = recycle"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	for _, gone := range []string{"directory =", "writeable", "veto files"} {
		if strings.Contains(out, gone) {
			t.Errorf("%q should be gone:\n%s", gone, out)
		}
	}
}

func TestRenameAndDelete(t *testing.T) {
	c, orig := loadStock(t, "2604")
	s := Share{Name: "tmp", Path: "/srv/tmp", Browseable: true}
	if err := c.PutShare("", s); err != nil {
		t.Fatal(err)
	}
	s.Name = "scratch"
	if err := c.PutShare("tmp", s); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Share("tmp"); ok {
		t.Fatal("old name still present")
	}
	if err := c.DeleteShare("scratch"); err != nil {
		t.Fatal(err)
	}
	if c.String() != orig {
		t.Fatal("add, rename, delete should restore the stock file")
	}
}

func TestSystemSectionsProtected(t *testing.T) {
	c, _ := loadStock(t, "2404")
	if err := c.DeleteShare("printers"); err == nil {
		t.Error("deleting [printers] should fail")
	}
	if err := c.PutShare("print$", Share{Name: "print$"}); err == nil {
		t.Error("editing [print$] should fail")
	}
	if err := c.PutShare("", Share{Name: "Homes"}); err == nil {
		t.Error("creating [homes] should fail")
	}
}

func TestExtraCannotShadowManaged(t *testing.T) {
	c := Parse("")
	err := c.PutShare("", Share{Name: "x", Path: "/x", Extra: []ini.Param{{Key: "Writeable", Value: "yes"}}})
	if err == nil {
		t.Fatal("a managed key in Extra should be rejected")
	}
}

// fakeTestparm installs a script standing in for testparm.
func fakeTestparm(t *testing.T, stderr string, exit int) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "testparm")
	script := "#!/bin/sh\nprintf '%s' '" + stderr + "' >&2\nexit " + string(rune('0'+exit)) + "\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	old := TestparmBin
	TestparmBin = p
	t.Cleanup(func() { TestparmBin = old })
}

func TestTestparm(t *testing.T) {
	fakeTestparm(t, "Load smb config files from x\nWARNING: lock directory /run/samba does not exist\n", 0)
	if err := Testparm("x"); err != nil {
		t.Errorf("warnings alone should pass: %v", err)
	}

	fakeTestparm(t, "Unknown parameter encountered: \"bogus\"\nIgnoring unknown parameter \"bogus\"\n", 0)
	var ve *ValidationError
	if err := Testparm("x"); !errors.As(err, &ve) || !strings.Contains(ve.Problems[0], "bogus") {
		t.Errorf("unknown parameter should fail: %v", err)
	}

	fakeTestparm(t, "Load smb config files from x\nset_variable_helper(maybe): value is not boolean!\nError loading services.\n", 1)
	if err := Testparm("x"); !errors.As(err, &ve) || len(ve.Problems) != 2 ||
		!strings.Contains(ve.Problems[0], "not boolean") {
		t.Errorf("exit 1 should fail with the detail line: %v", err)
	}

	TestparmBin = "/nonexistent/testparm"
	if err := Testparm("x"); err == nil || errors.As(err, &ve) {
		t.Errorf("missing binary should be a plain error: %v", err)
	}
}

func TestCheckShareName(t *testing.T) {
	for _, ok := range []string{"media", "Family Photos", "backup-2026", "Vidéos"} {
		if err := CheckShareName(ok); err != nil {
			t.Errorf("%q rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"", " lead", "a/b", "x]", "global", "Print$", strings.Repeat("a", 81), "pct%U"} {
		if CheckShareName(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
