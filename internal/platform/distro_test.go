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
		wantBase  string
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
			wantOK: true, wantBase: "24.04", wantLabel: "Ubuntu 24.04",
		},
		{
			name: "ubuntu 26.04",
			osRelease: `PRETTY_NAME="Ubuntu 26.04 LTS"
VERSION_ID="26.04"
ID=ubuntu
ID_LIKE=debian
UBUNTU_CODENAME=resolute`,
			wantOK: true, wantBase: "26.04", wantLabel: "Ubuntu 26.04",
		},
		{
			name: "linux mint on noble",
			osRelease: `NAME="Linux Mint"
PRETTY_NAME="Linux Mint 22"
ID=linuxmint
ID_LIKE="ubuntu debian"
VERSION_ID="22"
UBUNTU_CODENAME=noble`,
			wantOK: true, wantBase: "24.04", wantLabel: "Linux Mint 22 (Ubuntu 24.04)",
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
			base, ok := d.Base()
			if ok != tc.wantOK || base != tc.wantBase {
				t.Errorf("Base() = %q, %v; want %q, %v", base, ok, tc.wantBase, tc.wantOK)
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
