// Package backup keeps timestamped copies of config files next to the
// originals, e.g. /etc/samba/smb.conf.bak_261205-143207, and prunes all but
// the newest few.
package backup

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Keep is how many backups are kept per file.
const Keep = 5

const (
	suffix     = ".bak_"
	timeLayout = "060102-150405" // YYMMDD-HHMMSS
)

var nameRe = regexp.MustCompile(`^\d{6}-\d{6}(-\d+)?$`)

// Backup is one backup file.
type Backup struct {
	Path string
	Time time.Time
}

// Name returns the backup file name for path at time t.
func Name(path string, t time.Time) string {
	return path + suffix + t.Format(timeLayout)
}

// Create copies path to a new backup, keeping mode and ownership, and returns
// the backup's path. If path does not exist there is nothing to back up and
// Create returns "", nil.
func Create(path string, now time.Time) (string, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}

	// Two applies within the same second get -2, -3, ... appended.
	dest := Name(path, now)
	for n := 2; fileExists(dest); n++ {
		dest = fmt.Sprintf("%s-%d", Name(path, now), n)
	}
	if err := WriteFileLike(dest, data, info); err != nil {
		return "", err
	}
	return dest, nil
}

// List returns path's backups, newest first.
func List(path string) ([]Backup, error) {
	matches, err := filepath.Glob(globEscape(path) + suffix + "*")
	if err != nil {
		return nil, err
	}
	var out []Backup
	for _, m := range matches {
		stamp := strings.TrimPrefix(m, path+suffix)
		if !nameRe.MatchString(stamp) {
			continue
		}
		t, err := time.ParseInLocation(timeLayout, stamp[:len(timeLayout)], time.Local)
		if err != nil {
			continue
		}
		out = append(out, Backup{Path: m, Time: t})
	}
	slices.SortFunc(out, func(a, b Backup) int { return compareStamp(b.Path, a.Path) })
	return out, nil
}

// compareStamp orders backup names so that "-10" sorts after "-9".
func compareStamp(a, b string) int {
	if len(a) != len(b) {
		pa, pb := strings.LastIndex(a, suffix), strings.LastIndex(b, suffix)
		sa, sb := a[pa:], b[pb:]
		if sa[:len(suffix)+len(timeLayout)] == sb[:len(suffix)+len(timeLayout)] {
			return len(a) - len(b)
		}
	}
	return strings.Compare(a, b)
}

// Prune deletes all but the newest keep backups of path.
func Prune(path string, keep int) error {
	list, err := List(path)
	if err != nil {
		return err
	}
	for i := keep; i < len(list); i++ {
		if err := os.Remove(list[i].Path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// WriteFileLike writes data to dest with the mode and owner of info. It
// writes to a temporary file in the same folder and renames it into place,
// so dest is never left half-written.
func WriteFileLike(dest string, data []byte, info os.FileInfo) error {
	return writeAtomic(dest, data, func(tmp string) error { return CopyAttrs(tmp, info) })
}

// WriteFileMode writes a new file the same way, with mode perm and the
// current user as owner.
func WriteFileMode(dest string, data []byte, perm os.FileMode) error {
	return writeAtomic(dest, data, func(tmp string) error { return os.Chmod(tmp, perm) })
}

func writeAtomic(dest string, data []byte, attrs func(tmp string) error) error {
	tmp, err := os.CreateTemp(filepath.Dir(dest), "."+filepath.Base(dest)+".sharemaster-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after a successful rename

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := attrs(tmpName); err != nil {
		return err
	}
	return os.Rename(tmpName, dest)
}

// CopyAttrs gives path the permission bits and owner recorded in info.
func CopyAttrs(path string, info os.FileInfo) error {
	if err := os.Chmod(path, info.Mode().Perm()); err != nil {
		return err
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		if err := os.Lchown(path, int(st.Uid), int(st.Gid)); err != nil && !os.IsPermission(err) {
			return err
		}
	}
	return nil
}

func fileExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func globEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`)
	return r.Replace(s)
}
