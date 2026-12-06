// Package changes holds the pending-change queue and the Apply transaction.
//
// Every edit the user makes becomes a Change in the Queue. Nothing touches the
// system until Apply: BuildPlan loads the live files, replays every change on
// a copy, diffs and validates the result; Apply then runs it in this order:
//
//  1. "before" actions: create Linux users, create folders, set owner/mode
//  2. back up each config file that changes
//  3. write the new files (each via temp file + atomic rename)
//  4. reload: Samba reload, NFS server and rpc.statd restart (if nfs.conf
//     changed), exportfs -ra
//  5. if a write or reload fails, restore every written file from the
//     pre-apply content and reload again
//  6. "after" actions: Samba password database changes
//  7. prune old backups
package changes

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"time"

	udiff "github.com/aymanbagabas/go-udiff"

	"github.com/LooseCannon0/sharemaster/internal/accounts"
	"github.com/LooseCannon0/sharemaster/internal/exports"
	"github.com/LooseCannon0/sharemaster/internal/nfsconf"
	"github.com/LooseCannon0/sharemaster/internal/platform"
	"github.com/LooseCannon0/sharemaster/internal/sambaconf"
	"github.com/LooseCannon0/sharemaster/internal/sysops"
)

// Paths are the config files sharemaster manages.
type Paths struct {
	SmbConf    string
	Exports    string
	ExportsDir string // read-only: /etc/exports.d
	NFSConf    string
	Passwd     string // read-only: Linux users
	Group      string // read-only: Linux groups
}

// DefaultPaths are the real system files.
func DefaultPaths() Paths {
	return Paths{
		SmbConf:    sambaconf.DefaultPath,
		Exports:    exports.DefaultPath,
		ExportsDir: exports.DefaultDir,
		NFSConf:    nfsconf.DefaultPath,
		Passwd:     accounts.DefaultPasswd,
		Group:      accounts.DefaultGroup,
	}
}

// PathsUnder returns the same layout below a different /etc (dev mode).
func PathsUnder(etc string) Paths {
	return Paths{
		SmbConf:    filepath.Join(etc, "samba", "smb.conf"),
		Exports:    filepath.Join(etc, "exports"),
		ExportsDir: filepath.Join(etc, "exports.d"),
		NFSConf:    filepath.Join(etc, "nfs.conf"),
		Passwd:     filepath.Join(etc, "passwd"),
		Group:      filepath.Join(etc, "group"),
	}
}

// Configs are the parsed config files. Samba is nil when smb.conf does not
// exist (Samba is not installed). A missing nfs.conf is empty: Alpine ships
// none, and Apply creates it when needed.
type Configs struct {
	Samba   *sambaconf.Config
	Exports *exports.File
	NFS     *nfsconf.Config
}

// LoadConfigs reads all managed files.
func LoadConfigs(p Paths) (*Configs, error) {
	c := &Configs{}
	var err error
	if c.Samba, err = sambaconf.Load(p.SmbConf); err != nil {
		if !os.IsNotExist(err) {
			return nil, err
		}
		c.Samba = nil
	}
	if c.Exports, err = exports.Load(p.Exports); err != nil {
		return nil, err
	}
	if c.NFS, err = nfsconf.Load(p.NFSConf); err != nil {
		if !os.IsNotExist(err) {
			return nil, err
		}
		c.NFS = nfsconf.Parse("")
	}
	return c, nil
}

// Change is one queued edit.
type Change struct {
	ID      int
	Summary string // e.g. "Add Samba share [media]"
	// Edit changes config files. May be nil for action-only changes.
	Edit func(*Configs) error
	// Actions are system changes made alongside the edit.
	Actions []sysops.Action
}

// Queue is the ordered list of pending changes.
type Queue struct {
	items []Change
	next  int
}

// Add appends a change and returns its ID.
func (q *Queue) Add(c Change) int {
	q.next++
	c.ID = q.next
	q.items = append(q.items, c)
	return c.ID
}

// Remove drops a change by ID.
func (q *Queue) Remove(id int) {
	q.items = slices.DeleteFunc(q.items, func(c Change) bool { return c.ID == id })
}

// Items returns the pending changes in order.
func (q *Queue) Items() []Change { return slices.Clone(q.items) }

// Len returns the number of pending changes.
func (q *Queue) Len() int { return len(q.items) }

// Clear empties the queue (after a successful Apply).
func (q *Queue) Clear() { q.items = nil }

// Env is what Apply needs from the outside world.
type Env struct {
	Family   platform.Family // how services are reloaded
	Paths    Paths
	Run      sysops.Runner
	Testparm func(path string) error
	Now      func() time.Time
}

// FileChange is one config file that Apply will rewrite.
type FileChange struct {
	Path   string
	Before string
	After  string
	Diff   string // unified diff, Before → After
	New    bool   // the file does not exist yet (nfs.conf on Alpine)
}

// Plan is what Apply will do, for the preview screen.
type Plan struct {
	Files       []FileChange
	Before      []sysops.Action
	After       []sysops.Action
	Problems    []string // anything here blocks Apply
	ReloadSamba bool
	RestartNFS  bool // nfs.conf changed: restart the NFS server and rpc.statd
	ReexportNFS bool
}

// Replay loads the live files twice and applies every queued edit to the
// second copy. Edits that fail are reported as problems and skipped. Screens
// use cand to show what the system will look like after Apply.
func Replay(q *Queue, p Paths) (live, cand *Configs, problems []string, err error) {
	if live, err = LoadConfigs(p); err != nil {
		return nil, nil, nil, err
	}
	if cand, err = LoadConfigs(p); err != nil {
		return nil, nil, nil, err
	}
	for _, c := range q.items {
		if c.Edit == nil {
			continue
		}
		if err := c.Edit(cand); err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", c.Summary, err))
		}
	}
	return live, cand, problems, nil
}

// BuildPlan replays the queue on fresh copies of the live files and checks
// the result. It never modifies the system.
func BuildPlan(q *Queue, env Env) (*Plan, error) {
	live, cand, problems, err := Replay(q, env.Paths)
	if err != nil {
		return nil, err
	}
	plan := &Plan{Problems: problems}
	// Changes that rely on the same new account or folder each carry a copy
	// of the action that creates it, so removing one change never strands
	// another. Identical copies run once, at the first one's position.
	var seen []sysops.Action
	for _, c := range q.items {
		for _, a := range c.Actions {
			if slices.ContainsFunc(seen, func(b sysops.Action) bool { return reflect.DeepEqual(a, b) }) {
				continue
			}
			seen = append(seen, a)
			if a.Phase() == sysops.Before {
				plan.Before = append(plan.Before, a)
			} else {
				plan.After = append(plan.After, a)
			}
		}
	}

	if live.Samba != nil && cand.Samba != nil {
		if fc, ok := fileChange(env.Paths.SmbConf, live.Samba.String(), cand.Samba.String()); ok {
			plan.Files = append(plan.Files, fc)
			plan.ReloadSamba = true
			plan.Problems = append(plan.Problems, validateSamba(env, fc.After)...)
		}
	}
	if fc, ok := fileChange(env.Paths.Exports, live.Exports.String(), cand.Exports.String()); ok {
		plan.Files = append(plan.Files, fc)
		plan.ReexportNFS = true
		plan.Problems = append(plan.Problems, validateExports(live.Exports, cand.Exports)...)
	}
	if fc, ok := fileChange(env.Paths.NFSConf, live.NFS.String(), cand.NFS.String()); ok {
		plan.Files = append(plan.Files, fc)
		plan.RestartNFS = true
	}
	return plan, nil
}

func fileChange(path, before, after string) (FileChange, bool) {
	if before == after {
		return FileChange{}, false
	}
	_, err := os.Stat(path)
	return FileChange{
		Path:   path,
		Before: before,
		After:  after,
		Diff:   udiff.Unified(path, path+" (new)", before, after),
		New:    os.IsNotExist(err),
	}, true
}

// validateSamba runs testparm on the candidate content in a private temp file.
func validateSamba(env Env, content string) []string {
	if env.Testparm == nil {
		return nil
	}
	tmp, err := os.CreateTemp("", "sharemaster-smb-*.conf")
	if err != nil {
		return []string{"cannot check smb.conf: " + err.Error()}
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.WriteString(content)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		return []string{"cannot check smb.conf: write failed"}
	}
	if err := env.Testparm(tmp.Name()); err != nil {
		var ve *sambaconf.ValidationError
		if errors.As(err, &ve) {
			out := make([]string, len(ve.Problems))
			for i, p := range ve.Problems {
				out[i] = "smb.conf: " + p
			}
			return out
		}
		return []string{"smb.conf: " + err.Error()}
	}
	return nil
}

// validateExports checks every export that is new or changed. Lines the user
// wrote by hand and that sharemaster did not touch are left to exportfs.
func validateExports(live, cand *exports.File) []string {
	var out []string
	for _, e := range cand.Exports() {
		if old, ok := live.Get(e.Path); ok && exports.Format(old) == exports.Format(e) {
			continue
		}
		for _, err := range exports.Check(e) {
			out = append(out, fmt.Sprintf("exports %s: %v", e.Path, err))
		}
	}
	return out
}
