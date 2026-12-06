// Package devdata holds the stock config files from fresh Ubuntu and Alpine
// installs. Tests use them as fixtures, and dev mode (SHAREMASTER_DEV=1)
// copies them into a temp folder so the app can run on any machine without
// touching /etc.
package devdata

import (
	"embed"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/LooseCannon0/sharemaster/internal/platform"
)

// Stock files, named <file>.<release>, e.g. smb.conf.ubuntu2404. Alpine
// 3.22 to 3.25 ship the same files (3.25 adds one system group), so only
// 3.25's are kept. Alpine ships no nfs.conf.
//
//go:embed stock
var Stock embed.FS

// Releases with stock files. Ubuntu24 is the default for dev mode and tests.
const (
	Ubuntu24 = "ubuntu2404"
	Ubuntu26 = "ubuntu2604"
	Alpine   = "alpine325"
)

// Family is the distro family of a stock release.
func Family(release string) platform.Family {
	if strings.HasPrefix(release, "alpine") {
		return platform.Alpine
	}
	return platform.Ubuntu
}

// Install copies the stock smb.conf, exports, nfs.conf, passwd and group
// (with Samba and the NFS server installed) for a release into dir, laid out
// like the real system (dir/etc/samba/smb.conf, ...), and returns dir/etc.
func Install(dir, release string) (etc string, err error) {
	etc = filepath.Join(dir, "etc")
	files := map[string]string{
		"smb.conf": filepath.Join(etc, "samba", "smb.conf"),
		"exports":  filepath.Join(etc, "exports"),
		"nfs.conf": filepath.Join(etc, "nfs.conf"),
		"passwd":   filepath.Join(etc, "passwd"),
		"group":    filepath.Join(etc, "group"),
	}
	for name, dest := range files {
		data, err := Stock.ReadFile("stock/" + name + "." + release)
		if errors.Is(err, fs.ErrNotExist) && name == "nfs.conf" {
			continue
		}
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(dest, data, 0o644); err != nil {
			return "", err
		}
	}
	return etc, nil
}
