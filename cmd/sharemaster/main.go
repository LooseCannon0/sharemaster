// Command sharemaster is a terminal UI for managing NFS exports, Samba shares
// and Samba users on a headless server.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/LooseCannon0/sharemaster/internal/changes"
	"github.com/LooseCannon0/sharemaster/internal/devdata"
	"github.com/LooseCannon0/sharemaster/internal/platform"
	"github.com/LooseCannon0/sharemaster/internal/sambaconf"
	"github.com/LooseCannon0/sharemaster/internal/sysops"
	"github.com/LooseCannon0/sharemaster/internal/tui"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

// devEnvVar, when set to "1" (Ubuntu 24.04) or "alpine" (Alpine 3.25),
// skips the distro and root checks and runs on that release's sample files,
// so the UI can be developed on any machine. Intentionally not documented in
// --help.
const devEnvVar = "SHAREMASTER_DEV"

var devReleases = map[string]struct{ stock, label string }{
	"1":      {devdata.Ubuntu24, "Ubuntu 24.04"},
	"alpine": {devdata.Alpine, "Alpine 3.25"},
}

func main() {
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: sharemaster [--version]\n\n"+
			"Terminal UI for managing NFS exports, Samba shares and Samba users. Run it as root.\n"+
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

	env, family, err := checkEnvironment()
	if err != nil {
		fmt.Fprintln(os.Stderr, "sharemaster:", err)
		os.Exit(1)
	}

	devDir, err := wireSystem(&env, family)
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
func wireSystem(env *tui.Env, family platform.Family) (devDir string, err error) {
	env.Folder = sysops.FolderOwner
	env.Changes = changes.Env{
		Family:   family,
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
	etc, err := devdata.Install(devDir, devReleases[os.Getenv(devEnvVar)].stock)
	if err != nil {
		return "", err
	}
	env.Changes.Paths = changes.PathsUnder(etc)
	sys := devdata.NewSystem(etc, family)
	env.Changes.Run = sys
	env.Folder = sys.Folder
	if _, err := exec.LookPath(sambaconf.TestparmBin); err != nil {
		env.Changes.Testparm = nil // no Samba on this machine: skip that check
	}
	return devDir, nil
}

// checkEnvironment refuses to start on unsupported distros or without root,
// unless dev mode is on.
func checkEnvironment() (tui.Env, platform.Family, error) {
	env := tui.Env{Version: version}
	if dev, ok := devReleases[os.Getenv(devEnvVar)]; ok {
		env.DevMode = true
		env.DistroLabel = dev.label
		return env, devdata.Family(dev.stock), nil
	}

	distro, err := platform.LoadOSRelease(platform.DefaultOSReleasePath)
	if err != nil {
		return env, "", fmt.Errorf("cannot identify this system (%v).\nSupported: %s", err, platform.SupportedSummary())
	}
	env.DistroLabel = distro.Label()
	rel, ok := distro.Release()
	if !ok {
		return env, "", fmt.Errorf("%s is not supported.\nSupported: %s", env.DistroLabel, platform.SupportedSummary())
	}
	if os.Geteuid() != 0 {
		hint := "sudo sharemaster"
		if rel.Family == platform.Alpine {
			hint = "doas sharemaster, or log in as root"
		}
		return env, "", fmt.Errorf("must be run as root. Try: %s", hint)
	}
	return env, rel.Family, nil
}
