package accounts

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func stockDB(t *testing.T) *DB {
	t.Helper()
	db, err := Load("../devdata/stock/passwd.ubuntu2404", "../devdata/stock/group.ubuntu2404")
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestLoadStock(t *testing.T) {
	db := stockDB(t)
	u, ok := db.User("ubuntu")
	if !ok || u.UID != 1000 || u.GID != 1000 {
		t.Fatalf("ubuntu = %+v %v", u, ok)
	}
	if g, ok := db.Group("sudo"); !ok || !slices.Contains(g.Members, "ubuntu") {
		t.Fatalf("sudo group = %+v", g)
	}
	if g, ok := db.GroupByID(65534); !ok || g.Name != "nogroup" {
		t.Fatalf("65534 = %+v", g)
	}
	if _, ok := db.User("nas"); ok {
		t.Fatal("unexpected user nas")
	}
}

func TestFreeID(t *testing.T) {
	db := stockDB(t)
	id, err := db.FreeID()
	if err != nil || id != 1001 {
		t.Fatalf("FreeID = %d, %v", id, err)
	}
	if id, _ := db.FreeID(1001, 1002); id != 1003 {
		t.Fatalf("FreeID with taken = %d", id)
	}
	// A GID in use blocks the number even if the UID is free.
	db.Groups = append(db.Groups, Group{Name: "family", GID: 1001})
	if id, _ := db.FreeID(); id != 1002 {
		t.Fatalf("FreeID with group 1001 = %d", id)
	}
}

func TestMissingFilesAreEmpty(t *testing.T) {
	dir := t.TempDir()
	db, err := Load(filepath.Join(dir, "passwd"), filepath.Join(dir, "group"))
	if err != nil || len(db.Users) != 0 {
		t.Fatalf("%v %v", db, err)
	}
}

func TestSkipsCommentsAndNIS(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "passwd")
	os.WriteFile(p, []byte("# comment\n+::::::\nbad\nalice:x:1001:1001::/home/alice:/bin/bash\n"), 0o644)
	db, err := Load(p, "")
	if err != nil || len(db.Users) != 1 || db.Users[0].Name != "alice" {
		t.Fatalf("%+v %v", db, err)
	}
}

func TestParsePdbedit(t *testing.T) {
	// Real output from Ubuntu 24.04 and 26.04 (other lines trimmed).
	out := "---------------\nUnix username:        alice\nNT username:          \nAccount Flags:        [U          ]\n" +
		"---------------\nUnix username:        bob\nAccount Flags:        [DU         ]\n"
	got := ParsePdbedit(out)
	want := []SambaUser{{Name: "alice"}, {Name: "bob", Disabled: true}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v", got)
	}
}
