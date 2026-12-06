package platform

import (
	"strings"
	"testing"
)

func TestParseAndSupport(t *testing.T) {
	cases := []struct {
		name      string
		osRelease string
		wantOK    bool
		wantRel   Release
		wantLabel string
	}{
		{
			name: "ubuntu 24.04",
			osRelease: `PRETTY_NAME="Ubuntu 24.04.1 LTS"
NAME="Ubuntu"
VERSION_ID="24.04"
ID=ubuntu
ID_LIKE=debian
UBUNTU_CODENAME=noble`,
			wantOK: true, wantRel: Release{Ubuntu, "24.04"}, wantLabel: "Ubuntu 24.04",
		},
		{
			name: "ubuntu 26.04",
			osRelease: `PRETTY_NAME="Ubuntu 26.04 LTS"
VERSION_ID="26.04"
ID=ubuntu
ID_LIKE=debian
UBUNTU_CODENAME=resolute`,
			wantOK: true, wantRel: Release{Ubuntu, "26.04"}, wantLabel: "Ubuntu 26.04",
		},
		{
			name: "linux mint on noble",
			osRelease: `NAME="Linux Mint"
PRETTY_NAME="Linux Mint 22"
ID=linuxmint
ID_LIKE="ubuntu debian"
VERSION_ID="22"
UBUNTU_CODENAME=noble`,
			wantOK: true, wantRel: Release{Ubuntu, "24.04"}, wantLabel: "Linux Mint 22 (Ubuntu 24.04)",
		},
		{
			name: "ubuntu interim release",
			osRelease: `PRETTY_NAME="Ubuntu 25.10"
VERSION_ID="25.10"
ID=ubuntu
UBUNTU_CODENAME=questing`,
			wantOK: false, wantLabel: "Ubuntu 25.10",
		},
		{
			name: "debian 13",
			osRelease: `PRETTY_NAME="Debian GNU/Linux 13 (trixie)"
VERSION_ID="13"
ID=debian`,
			wantOK: false, wantLabel: "Debian GNU/Linux 13 (trixie)",
		},
		{
			name: "fedora",
			osRelease: `NAME="Fedora Linux"
VERSION_ID=44
ID=fedora
PRETTY_NAME="Fedora Linux 44 (KDE Plasma Desktop Edition)"`,
			wantOK: false, wantLabel: "Fedora Linux 44 (KDE Plasma Desktop Edition)",
		},
		{
			name: "alpine 3.25",
			osRelease: `NAME="Alpine Linux"
ID=alpine
VERSION_ID=3.25.0
PRETTY_NAME="Alpine Linux v3.25"`,
			wantOK: true, wantRel: Release{Alpine, "3.25"}, wantLabel: "Alpine 3.25",
		},
		{
			name:      "alpine 3.22 point release",
			osRelease: "ID=alpine\nVERSION_ID=3.22.4\nPRETTY_NAME=\"Alpine Linux v3.22\"",
			wantOK:    true, wantRel: Release{Alpine, "3.22"}, wantLabel: "Alpine 3.22",
		},
		{
			name:      "alpine 3.21 (end of life)",
			osRelease: "ID=alpine\nVERSION_ID=3.21.5\nPRETTY_NAME=\"Alpine Linux v3.21\"",
			wantOK:    false, wantLabel: "Alpine Linux v3.21",
		},
		{
			name:      "alpine edge",
			osRelease: "ID=alpine\nVERSION_ID=3.25.0_alpha20261201\nPRETTY_NAME=\"Alpine Linux edge\"",
			wantOK:    false, wantLabel: "Alpine Linux edge",
		},
		{
			name:      "postmarketOS (alpine-based, own versions)",
			osRelease: "ID=postmarketos\nID_LIKE=alpine\nVERSION_ID=v25.12\nPRETTY_NAME=\"postmarketOS v25.12\"",
			wantOK:    false, wantLabel: "postmarketOS v25.12",
		},
		{
			name:      "non-ubuntu claiming noble codename",
			osRelease: "ID=fedora\nUBUNTU_CODENAME=noble\nPRETTY_NAME=Weird",
			wantOK:    false, wantLabel: "Weird",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, err := ParseOSRelease(strings.NewReader(tc.osRelease))
			if err != nil {
				t.Fatal(err)
			}
			rel, ok := d.Release()
			if ok != tc.wantOK || (ok && rel != tc.wantRel) {
				t.Errorf("Release() = %v, %v; want %v, %v", rel, ok, tc.wantRel, tc.wantOK)
			}
			if got := d.Label(); got != tc.wantLabel {
				t.Errorf("Label() = %q; want %q", got, tc.wantLabel)
			}
		})
	}
}

func TestUnquote(t *testing.T) {
	cases := map[string]string{
		`plain`:          "plain",
		`"double"`:       "double",
		`'single'`:       "single",
		`"a \"q\" \\ b"`: `a "q" \ b`,
		`""`:             "",
		`"`:              `"`,
	}
	for in, want := range cases {
		if got := unquote(in); got != want {
			t.Errorf("unquote(%s) = %q; want %q", in, got, want)
		}
	}
}
