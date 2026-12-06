// Package sysops runs the system commands sharemaster needs (useradd or
// adduser, mkdir, chown, chmod, smbpasswd, ...). Everything goes through a Runner so that dev
// mode and tests can record commands instead of executing them.
package sysops

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
	"sync"
)

// Runner executes a command. stdin may be empty. The returned error includes
// the command's stderr so it can be shown to the user.
type Runner interface {
	Run(stdin string, name string, args ...string) (stdout string, err error)
}

// Exec runs commands for real.
type Exec struct{}

// Run implements Runner.
func (Exec) Run(stdin string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		if msg != "" {
			return out.String(), fmt.Errorf("%s: %w: %s", name, err, msg)
		}
		return out.String(), fmt.Errorf("%s: %w", name, err)
	}
	return out.String(), nil
}

// Call is one recorded command.
type Call struct {
	Name  string
	Args  []string
	Stdin string
}

func (c Call) String() string {
	return strings.TrimSpace(c.Name + " " + strings.Join(c.Args, " "))
}

// Recorder records commands instead of running them. Used by dev mode and
// tests. Fail, if set, decides whether a command should fail.
type Recorder struct {
	mu    sync.Mutex
	Calls []Call
	Fail  func(c Call) error
}

// Run implements Runner.
func (r *Recorder) Run(stdin string, name string, args ...string) (string, error) {
	c := Call{Name: name, Args: args, Stdin: stdin}
	r.mu.Lock()
	r.Calls = append(r.Calls, c)
	r.mu.Unlock()
	if r.Fail != nil {
		if err := r.Fail(c); err != nil {
			return "", err
		}
	}
	return "", nil
}

// Commands returns the recorded commands as strings, without stdin.
func (r *Recorder) Commands() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.Calls))
	for i, c := range r.Calls {
		out[i] = c.String()
	}
	return out
}
