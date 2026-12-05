// Command sharemaster is a terminal UI for managing NFS exports, Samba shares
// and Samba users on a headless server.
package main

import (
	"flag"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"github.com/LooseCannon0/sharemaster/internal/platform"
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

	if _, err := tea.NewProgram(tui.New(env)).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "sharemaster:", err)
		os.Exit(1)
	}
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
