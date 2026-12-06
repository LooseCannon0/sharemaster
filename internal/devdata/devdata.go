// Package devdata holds the stock config files from fresh Ubuntu installs.
// Tests use them as fixtures, and dev mode (SHAREMASTER_DEV=1) copies them
// into a temp folder so the app can run on any machine without touching /etc.
package devdata

import (
	"embed"
	"os"
	"path/filepath"
)

// Stock files, named <file>.ubuntu<release>, e.g. smb.conf.ubuntu2404.
//
//go:embed stock
var Stock embed.FS

// Release is the stock release dev mode uses.
const Release = "2404"

// Install copies the stock smb.conf, exports, nfs.conf, passwd and group
// (with Samba and the NFS server installed) for Release into dir, laid out
// like the real system (dir/etc/samba/smb.conf, ...), and returns dir/etc.
func Install(dir string) (etc string, err error) {
	etc = filepath.Join(dir, "etc")
	files := map[string]string{
		"smb.conf": filepath.Join(etc, "samba", "smb.conf"),
		"exports":  filepath.Join(etc, "exports"),
		"nfs.conf": filepath.Join(etc, "nfs.conf"),
		"passwd":   filepath.Join(etc, "passwd"),
		"group":    filepath.Join(etc, "group"),
	}
	for name, dest := range files {
		data, err := Stock.ReadFile("stock/" + name + ".ubuntu" + Release)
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
