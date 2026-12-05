package backup

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCreateListPrune(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "smb.conf")
	if err := os.WriteFile(path, []byte("v1"), 0o640); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 5, 14, 32, 7, 0, time.Local)

	first, err := Create(path, base)
	if err != nil {
		t.Fatal(err)
	}
	if want := path + ".bak_261205-143207"; first != want {
		t.Fatalf("backup name = %s, want %s", first, want)
	}
	if info, _ := os.Stat(first); info.Mode().Perm() != 0o640 {
		t.Errorf("mode = %v, want 0640", info.Mode().Perm())
	}

	// Same second: suffixed, not overwritten.
	second, _ := Create(path, base)
	if second != first+"-2" {
		t.Fatalf("same-second backup = %s", second)
	}
	for i := 1; i <= 10; i++ {
		if _, err := Create(path, base.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	// Unrelated files must be ignored.
	os.WriteFile(path+".bak_notes", nil, 0o644)
	os.WriteFile(path+".orig", nil, 0o644)

	list, _ := List(path)
	if len(list) != 12 {
		t.Fatalf("listed %d backups, want 12", len(list))
	}
	if filepath.Base(list[0].Path) != "smb.conf.bak_261205-144207" {
		t.Errorf("newest = %s", list[0].Path)
	}
	if list[len(list)-2].Path != second || list[len(list)-1].Path != first {
		t.Errorf("same-second ordering wrong: %s, %s", list[len(list)-2].Path, list[len(list)-1].Path)
	}

	if err := Prune(path, Keep); err != nil {
		t.Fatal(err)
	}
	list, _ = List(path)
	if len(list) != Keep {
		t.Fatalf("after prune: %d backups", len(list))
	}
	if filepath.Base(list[Keep-1].Path) != "smb.conf.bak_261205-143807" {
		t.Errorf("oldest kept = %s", list[Keep-1].Path)
	}
	for _, keep := range []string{path, path + ".bak_notes", path + ".orig"} {
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("%s should not be touched", keep)
		}
	}
}

func TestCreateMissingFile(t *testing.T) {
	got, err := Create(filepath.Join(t.TempDir(), "nope"), time.Now())
	if got != "" || err != nil {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestWriteFileLikeKeepsMode(t *testing.T) {
	dir := t.TempDir()
	ref := filepath.Join(dir, "ref")
	os.WriteFile(ref, []byte("x"), 0o600)
	info, _ := os.Stat(ref)
	dest := filepath.Join(dir, "dest")
	if err := WriteFileLike(dest, []byte("hello"), info); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dest)
	st, _ := os.Stat(dest)
	if string(got) != "hello" || st.Mode().Perm() != 0o600 {
		t.Fatalf("content %q mode %v", got, st.Mode().Perm())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Fatalf("temp file left behind: %v", entries)
	}
}
