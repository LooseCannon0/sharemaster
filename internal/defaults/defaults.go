// Package defaults holds the share presets offered by the forms.
//
// Presets differ only where there is a real reason. Ubuntu's Samba and NFS
// defaults already suit both large and small files, logging is server-wide
// (and already minimal), and the remaining speed settings (NFS async, Samba
// "strict sync = no") risk data loss on a crash, so no preset uses them.
package defaults

import (
	"github.com/LooseCannon0/sharemaster/internal/exports"
	"github.com/LooseCannon0/sharemaster/internal/sambaconf"
)

// Preset identifies a preset.
type Preset string

const (
	General Preset = "general"
	Media   Preset = "media"
)

// Info describes a preset for the UI.
type Info struct {
	ID          Preset
	Name        string
	Description string
}

// Presets in the order the forms show them. General is used for new shares.
var Presets = []Info{
	{General, "General", "Best-practice defaults: read-write for allowed users."},
	{Media, "Media library", "Many devices read, few write: read-only except for the write list."},
}

// nfsOther are the options every preset adds after access/sync/squash.
var nfsOther = []string{"no_subtree_check", "secure"}

// NFS applies a preset to an export form, keeping its path and clients.
//
// Both presets: sync, root_squash, no_subtree_check, secure.
// General: rw. Media: ro.
func NFS(p Preset, s exports.Simple) exports.Simple {
	s.ReadOnly = p == Media
	s.Async = false
	s.Squash = exports.SquashRoot
	s.AnonUID, s.AnonGID = "", ""
	s.Other = append([]string(nil), nfsOther...)
	return s
}

// Samba applies a preset to a share form, keeping its name, path, comment,
// users and lists, force user/group and extra parameters.
//
// Both presets: browseable = yes, guest ok = no, create mask = 0664,
// directory mask = 2775. General: read only = no. Media: read only = yes
// (users in the write list can still add files).
func Samba(p Preset, s sambaconf.Share) sambaconf.Share {
	s.ReadOnly = p == Media
	s.Browseable = true
	s.GuestOK = false
	s.CreateMask = "0664"
	s.DirectoryMask = "2775"
	return s
}

// NewExport is a blank export form with the General preset applied.
func NewExport() exports.Simple { return NFS(General, exports.Simple{}) }

// NewShare is a blank share form with the General preset applied.
func NewShare() sambaconf.Share { return Samba(General, sambaconf.Share{}) }

// FolderMode is the suggested mode for a folder created for a new share:
// group-writable with setgid, so files stay in the folder's group.
const FolderMode = "2775"
