package exports

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestToSimpleRoundTrip(t *testing.T) {
	line := "/srv/media 192.168.1.0/24(rw,sync,root_squash,no_subtree_check,secure) nas(rw,sync,root_squash,no_subtree_check,secure)"
	e := Parse(line).Exports()[0]
	s, ok := ToSimple(e)
	if !ok {
		t.Fatal("identical options should convert")
	}
	want := Simple{Path: "/srv/media", Clients: []string{"192.168.1.0/24", "nas"},
		Squash: SquashRoot, Other: []string{"no_subtree_check", "secure"}}
	if !reflect.DeepEqual(s, want) {
		t.Fatalf("got %+v\nwant %+v", s, want)
	}
	if got := Format(s.Export()); got != line {
		t.Fatalf("round trip:\n got  %s\n want %s", got, line)
	}
}

func TestToSimpleDefaultsAndOverrides(t *testing.T) {
	s, _ := ToSimple(Parse("/a host").Exports()[0])
	if !s.ReadOnly || s.Async || s.Squash != SquashRoot {
		t.Errorf("exports(5) defaults wrong: %+v", s)
	}
	s, _ = ToSimple(Parse("/a host(ro,async,all_squash,anonuid=1000,anongid=100,rw)").Exports()[0])
	if s.ReadOnly || !s.Async || s.Squash != SquashAll || s.AnonUID != "1000" || s.AnonGID != "100" {
		t.Errorf("got %+v", s)
	}
	s, _ = ToSimple(Parse("/a -no_root_squash h1 h2").Exports()[0])
	if s.Squash != SquashNone || len(s.Clients) != 2 {
		t.Errorf("default options not applied: %+v", s)
	}
}

func TestToSimpleRejectsMixed(t *testing.T) {
	if _, ok := ToSimple(Parse("/srv/x 10.0.0.1(rw) 10.0.0.2(ro)").Exports()[0]); ok {
		t.Fatal("different options per client must not convert")
	}
}

func TestLoadDir(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "b.exports"), []byte("/srv/b *(ro)\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "a.exports"), []byte("# c\n/srv/a h(rw)\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "ignored.conf"), []byte("/srv/z *(ro)\n"), 0o644)
	got, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Path != "/srv/a" || filepath.Base(got[1].Source) != "b.exports" {
		t.Fatalf("got %+v", got)
	}
	if none, err := LoadDir(filepath.Join(dir, "missing")); err != nil || len(none) != 0 {
		t.Fatalf("missing dir: %v %v", none, err)
	}
}
