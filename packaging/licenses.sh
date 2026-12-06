#!/bin/sh
# Prints the license of every Go module compiled into sharemaster, plus the
# Go standard library. The static binary contains their code, so these go
# into the package's copyright file and the tarball.
set -eu
pkg=${1:-./cmd/sharemaster}
# Distro Go packages may move the license out of GOROOT (Fedora does).
for f in "$(go env GOROOT)/LICENSE" /usr/share/licenses/golang/LICENSE /usr/share/doc/golang*/copyright; do
	if [ -f "$f" ]; then golicense=$f; break; fi
done
if [ -z "${golicense:-}" ]; then
	echo "licenses.sh: cannot find the Go license file" >&2
	exit 1
fi
echo "Go standard library ($(go env GOVERSION))"
echo
cat "$golicense"
go list -deps -f '{{with .Module}}{{.Path}} {{.Version}} {{.Dir}}{{end}}' "$pkg" | sort -u |
	grep -v '^github.com/LooseCannon0/' |
	while read -r path version dir; do
		for f in "$dir"/LICENSE* "$dir"/COPYING* "$dir"/NOTICE*; do
			[ -f "$f" ] || continue
			printf '\n%s\n\n%s %s (%s)\n\n' "--------------------------------------------------------------------------------" "$path" "$version" "$(basename "$f")"
			cat "$f"
		done
	done
