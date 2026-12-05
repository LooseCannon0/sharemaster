package ini

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var smbLike = Dialect{
	NormalizeKey: func(s string) string {
		return strings.ToLower(strings.Join(strings.Fields(s), ""))
	},
	NormalizeSection: strings.ToLower,
	Separator:        " = ",
	Indent:           "   ",
	Continuation:     true,
}

var nfsLike = Dialect{Separator: "="}

func TestRoundTripStockFiles(t *testing.T) {
	files, _ := filepath.Glob("../devdata/stock/*")
	if len(files) == 0 {
		t.Fatal("no stock files found")
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range []Dialect{smbLike, nfsLike} {
			if got := Parse(string(data), d).String(); got != string(data) {
				t.Errorf("%s: round trip changed the file", f)
			}
		}
	}
}

func TestRoundTripEdgeCases(t *testing.T) {
	for _, s := range []string{"", "\n", "no newline", "[a]\nx=1", "\r\n[a]\r\nk = v\r\n", "[unterminated\n"} {
		if got := Parse(s, smbLike).String(); got != s {
			t.Errorf("round trip of %q gave %q", s, got)
		}
	}
}

func TestStockSambaSections(t *testing.T) {
	data, _ := os.ReadFile("../devdata/stock/smb.conf.ubuntu2404")
	doc := Parse(string(data), smbLike)
	got := strings.Join(doc.Sections(), ",")
	if got != "global,printers,print$" {
		t.Fatalf("sections = %s (commented ;[homes] must not count)", got)
	}
	if v, _ := doc.Get("GLOBAL", "Map To Guest"); v != "bad user" {
		t.Errorf("case-insensitive get: %q", v)
	}
	if v, _ := doc.Get("global", "passwd chat"); !strings.HasPrefix(v, `*Enter\snew`) {
		t.Errorf("passwd chat = %q", v)
	}
}

func TestSetReplacesInPlace(t *testing.T) {
	in := "[share]\n    Read Only = yes\n   path = /a\n"
	doc := Parse(in, smbLike)
	doc.Set("share", "readonly", "no")
	want := "[share]\n    Read Only = no\n   path = /a\n"
	if got := doc.String(); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestSetRemovesDuplicates(t *testing.T) {
	doc := Parse("[s]\n a = 1\n b = 2\n a = 3\n", smbLike)
	doc.Set("s", "a", "9")
	if got, want := doc.String(), "[s]\n a = 9\n b = 2\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestSetAppendsAfterLastParam(t *testing.T) {
	in := "[a]\n   x = 1\n\n# about b\n[b]\n   y = 2\n"
	doc := Parse(in, smbLike)
	doc.Set("a", "z", "3")
	want := "[a]\n   x = 1\n   z = 3\n\n# about b\n[b]\n   y = 2\n"
	if got := doc.String(); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestSetAfterCommentedExample(t *testing.T) {
	data, _ := os.ReadFile("../devdata/stock/nfs.conf.ubuntu2404")
	doc := Parse(string(data), nfsLike)
	doc.Set("lockd", "port", "32767")
	doc.Set("lockd", "udp-port", "32767")
	out := doc.String()
	if !strings.Contains(out, "[lockd]\n# port=0\nport=32767\n# udp-port=0\nudp-port=32767\n") {
		t.Fatalf("lockd ports not placed after examples:\n%s", out)
	}
	if v, ok := doc.Get("lockd", "port"); !ok || v != "32767" {
		t.Fatalf("Get after Set = %q, %v", v, ok)
	}
}

func TestSetCreatesSection(t *testing.T) {
	doc := Parse("[global]\n   a = 1\n", smbLike)
	doc.Set("media", "path", "/srv/media")
	want := "[global]\n   a = 1\n\n[media]\n   path = /srv/media\n"
	if got := doc.String(); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestUnset(t *testing.T) {
	doc := Parse("[s]\n a = 1\n # keep\n a = 2\n b = 3\n", smbLike)
	doc.Unset("s", "A")
	if got, want := doc.String(), "[s]\n # keep\n b = 3\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestRemoveSectionKeepsNextSectionsComment(t *testing.T) {
	data, _ := os.ReadFile("../devdata/stock/smb.conf.ubuntu2604")
	doc := Parse(string(data), smbLike)
	doc.RemoveSection("printers")
	out := doc.String()
	if strings.Contains(out, "[printers]") || strings.Contains(out, "All Printers") {
		t.Fatal("printers section still present")
	}
	if !strings.Contains(out, "# Windows clients look for this share name") {
		t.Fatal("comment belonging to [print$] was removed")
	}
	if !doc.HasSection("print$") {
		t.Fatal("print$ lost")
	}
}

func TestAddThenRemoveRestoresFile(t *testing.T) {
	data, _ := os.ReadFile("../devdata/stock/smb.conf.ubuntu2404")
	doc := Parse(string(data), smbLike)
	doc.Set("media", "path", "/srv/media")
	doc.Set("media", "read only", "no")
	doc.RemoveSection("media")
	if doc.String() != string(data) {
		t.Fatal("adding then removing a section should restore the original file")
	}
}

func TestContinuationLines(t *testing.T) {
	in := "[s]\n   valid users = alice, \\\n      bob\n   path = /x\n"
	doc := Parse(in, smbLike)
	if v, _ := doc.Get("s", "valid users"); v != "alice, bob" {
		t.Fatalf("continued value = %q", v)
	}
	if doc.String() != in {
		t.Fatal("round trip with continuation changed file")
	}
	doc.Set("s", "valid users", "carol")
	if got, want := doc.String(), "[s]\n   valid users = carol\n   path = /x\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestRenameSection(t *testing.T) {
	doc := Parse("[old]\n a = 1\n", smbLike)
	doc.RenameSection("OLD", "new")
	if got := doc.String(); got != "[new]\n a = 1\n" {
		t.Fatalf("got %q", got)
	}
}
