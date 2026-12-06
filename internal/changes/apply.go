package changes

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/LooseCannon0/sharemaster/internal/backup"
	"github.com/LooseCannon0/sharemaster/internal/platform"
)

// Step is one line of the Apply result screen.
type Step struct {
	Desc string
	Err  error
}

// Result reports exactly what Apply did.
type Result struct {
	Steps      []Step
	Failed     bool // something went wrong; see Steps
	RolledBack bool // config files were restored to their pre-apply content
	// Partial lists system actions that ran before the failure and cannot be
	// undone automatically (created users, folders).
	Partial []string
}

func (r *Result) step(desc string, err error) error {
	r.Steps = append(r.Steps, Step{Desc: desc, Err: err})
	if err != nil {
		r.Failed = true
	}
	return err
}

// ErrStale means a config file was edited outside sharemaster between the
// preview and Apply.
var ErrStale = errors.New("changed outside sharemaster since the preview; review the changes again")

// Apply carries out a plan. See the package comment for the order.
func Apply(plan *Plan, env Env) Result {
	var res Result
	now := time.Now
	if env.Now != nil {
		now = env.Now
	}

	if len(plan.Problems) > 0 {
		res.step("Check changes", fmt.Errorf("%d problem(s) must be fixed first", len(plan.Problems)))
		return res
	}

	// 1. Users and folders.
	for _, a := range plan.Before {
		if res.step(a.Describe(), a.Run(env.Run)) != nil {
			return res
		}
		res.Partial = append(res.Partial, a.Describe())
	}

	// Refuse if a file changed since the preview.
	for _, f := range plan.Files {
		cur, err := os.ReadFile(f.Path)
		if f.New {
			if err == nil {
				res.step("Check "+f.Path, ErrStale)
				return res
			}
			continue
		}
		if err != nil {
			res.step("Read "+f.Path, err)
			return res
		}
		if string(cur) != f.Before {
			res.step("Check "+f.Path, ErrStale)
			return res
		}
	}

	// 2. Backups.
	for _, f := range plan.Files {
		if f.New {
			continue
		}
		b, err := backup.Create(f.Path, now())
		if res.step("Back up "+f.Path+" to "+b, err) != nil {
			return res
		}
	}

	// 3. Write.
	var written []FileChange
	for _, f := range plan.Files {
		err := write(f, f.After)
		if res.step("Write "+f.Path, err) != nil {
			rollback(&res, written, plan, env)
			return res
		}
		written = append(written, f)
	}

	// 4. Reload.
	if err := reload(&res, plan, env); err != nil {
		rollback(&res, written, plan, env)
		return res
	}

	// 6. Samba password database.
	for _, a := range plan.After {
		res.step(a.Describe(), a.Run(env.Run))
	}

	// 7. Prune.
	for _, f := range plan.Files {
		if err := backup.Prune(f.Path, backup.Keep); err != nil {
			res.step("Prune old backups of "+f.Path, err)
		}
	}
	return res
}

// write replaces a file, keeping its mode and owner. A new file gets mode
// 0644, like the config files the distros ship.
func write(f FileChange, content string) error {
	if f.New {
		return backup.WriteFileMode(f.Path, []byte(content), 0o644)
	}
	info, err := os.Stat(f.Path)
	if err != nil {
		return err
	}
	return backup.WriteFileLike(f.Path, []byte(content), info)
}

func reload(res *Result, plan *Plan, env Env) error {
	run := func(cmd ...string) error {
		_, err := env.Run.Run("", cmd[0], cmd[1:]...)
		return res.step("Run: "+strings.Join(cmd, " "), err)
	}
	alpine := env.Family == platform.Alpine
	if plan.ReloadSamba {
		cmd := []string{"systemctl", "try-reload-or-restart", "smbd.service"}
		if alpine {
			cmd = []string{"rc-service", "--ifstarted", "samba", "reload"}
		}
		if err := run(cmd...); err != nil {
			return err
		}
	}
	if plan.RestartNFS {
		if err := restartNFS(env, run); err != nil {
			return err
		}
	}
	if plan.ReexportNFS || plan.RestartNFS {
		if err := run("exportfs", "-ra"); err != nil {
			return err
		}
	}
	return nil
}

// restartNFS restarts the NFS server and rpc.statd, if running, so they read
// the new nfs.conf (statd also sets the lockd ports from it).
func restartNFS(env Env, run func(cmd ...string) error) error {
	if env.Family != platform.Alpine {
		return run("systemctl", "try-restart", "nfs-server.service", "rpc-statd.service")
	}
	// OpenRC restarts nfs in the background when rpc.statd, which nfs needs,
	// restarts. Stop nfs first and start it again once statd is back, so
	// each step has finished before the next.
	if _, err := env.Run.Run("", "rc-service", "nfs", "status"); err != nil {
		return run("rc-service", "--ifstarted", "rpc.statd", "restart") // nfs is not running
	}
	if err := run("rc-service", "nfs", "stop"); err != nil {
		return err
	}
	err := run("rc-service", "--ifstarted", "rpc.statd", "restart")
	return errors.Join(err, run("rc-service", "nfs", "start"))
}

// rollback restores every written file to its pre-apply content and reloads
// the services again so they run on the old config.
func rollback(res *Result, written []FileChange, plan *Plan, env Env) {
	if len(written) == 0 {
		return
	}
	ok := true
	for _, f := range written {
		desc, err := "Restore "+f.Path, error(nil)
		if f.New {
			desc, err = "Remove "+f.Path+" (it did not exist before)", os.Remove(f.Path)
		} else {
			err = write(f, f.Before)
		}
		if res.step(desc, err) != nil {
			ok = false
		}
	}
	// Reload with the old files; errors are recorded but there is nothing
	// further to fall back to.
	_ = reload(res, plan, env)
	res.RolledBack = ok
	res.Failed = true
}
