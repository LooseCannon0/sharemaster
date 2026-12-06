// Command sharemaster is a terminal UI for managing NFS exports, Samba shares
// and Samba users on a headless server.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/LooseCannon0/sharemaster/internal/accounts"
	"github.com/LooseCannon0/sharemaster/internal/changes"
	"github.com/LooseCannon0/sharemaster/internal/devdata"
	"github.com/LooseCannon0/sharemaster/internal/platform"
	"github.com/LooseCannon0/sharemaster/internal/sambaconf"
	"github.com/LooseCannon0/sharemaster/internal/sysops"
	"github.com/LooseCannon0/sharemaster/internal/tui"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

// devEnvVar, when set to "1", skips the distro and root checks so the UI can
// be developed on any machine. Intentionally not documented in --help.
const devEnvVar = "SHAREMASTER_DEV"

func main() {
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: sudo sharemaster [--version]\n\n"+
			"Terminal UI for managing NFS exports, Samba shares and Samba users.\n"+
			"Supported: %s.\n", platform.SupportedSummary())
	}
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("sharemaster", version)
		return
	}
	if flag.NArg() > 0 {
		flag.Usage()
		os.Exit(2)
	}

	env, err := checkEnvironment()
	if err != nil {
		fmt.Fprintln(os.Stderr, "sharemaster:", err)
		os.Exit(1)
	}

	devDir, err := wireSystem(&env)
	if err != nil {
		fmt.Fprintln(os.Stderr, "sharemaster:", err)
		os.Exit(1)
	}

	_, runErr := tea.NewProgram(tui.New(env)).Run()
	if devDir != "" {
		fmt.Fprintln(os.Stderr, "sharemaster: dev mode files are in", devDir)
	}
	if runErr != nil {
		fmt.Fprintln(os.Stderr, "sharemaster:", runErr)
		os.Exit(1)
	}
}

// wireSystem connects the app to the real system, or in dev mode to stock
// sample files in a temp folder with every command recorded instead of run.
// It returns the dev mode folder ("" otherwise).
func wireSystem(env *tui.Env) (devDir string, err error) {
	env.PathExists = func(p string) bool { _, err := os.Stat(p); return err == nil }
	env.PathOwner = pathOwner
	env.SambaUsers = func() ([]string, error) { return accounts.SambaUsers(sysops.Exec{}) }
	env.Changes = changes.Env{
		Paths:    changes.DefaultPaths(),
		Run:      sysops.Exec{},
		Testparm: sambaconf.Testparm,
		Now:      time.Now,
	}
	if !env.DevMode {
		return "", nil
	}
	devDir, err = os.MkdirTemp("", "sharemaster-dev-")
	if err != nil {
		return "", err
	}
	etc, err := devdata.Install(devDir)
	if err != nil {
		return "", err
	}
	env.Changes.Paths = changes.PathsUnder(etc)
	env.Changes.Run = &sysops.Recorder{}
	env.SambaUsers = nil // the sample system has no Samba users yet
	if _, err := exec.LookPath(sambaconf.TestparmBin); err != nil {
		env.Changes.Testparm = nil // no Samba on this machine: skip that check
	}
	return devDir, nil
}

func pathOwner(p string) (uid, gid int, ok bool) {
	fi, err := os.Stat(p)
	if err != nil {
		return 0, 0, false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, false
	}
	return int(st.Uid), int(st.Gid), true
}

// checkEnvironment refuses to start on unsupported distros or without root,
// unless dev mode is on.
func checkEnvironment() (tui.Env, error) {
	env := tui.Env{Version: version, DevMode: os.Getenv(devEnvVar) == "1"}

	distro, err := platform.LoadOSRelease(platform.DefaultOSReleasePath)
	if err != nil && !env.DevMode {
		return env, fmt.Errorf("cannot identify this system (%v).\nSupported: %s", err, platform.SupportedSummary())
	}
	env.DistroLabel = distro.Label()
	if env.DistroLabel == "" {
		env.DistroLabel = "unknown system"
	}
	if env.DevMode {
		return env, nil
	}

	if _, ok := distro.Base(); !ok {
		return env, fmt.Errorf("%s is not supported.\nSupported: %s", env.DistroLabel, platform.SupportedSummary())
	}
	if os.Geteuid() != 0 {
		return env, fmt.Errorf("must be run as root. Try: sudo sharemaster")
	}
	return env, nil
}
