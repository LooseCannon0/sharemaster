package sambaconf

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// TestparmBin is the testparm executable. Tests may replace it.
var TestparmBin = "testparm"

// ValidationError lists the problems testparm reported.
type ValidationError struct {
	Problems []string
}

func (e *ValidationError) Error() string {
	return "smb.conf is not valid:\n  " + strings.Join(e.Problems, "\n  ")
}

// Testparm checks the file at path with "testparm -s". Besides a non-zero
// exit, it treats unknown parameters as errors: testparm only warns about
// them, but they are almost always typos.
func Testparm(path string) error {
	cmd := exec.Command(TestparmBin, "-s", "--suppress-prompt", path)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	runErr := cmd.Run()

	var exitErr *exec.ExitError
	if runErr != nil && !errors.As(runErr, &exitErr) {
		return fmt.Errorf("running testparm: %w", runErr)
	}
	failed := exitErr != nil

	// On failure, report everything testparm said apart from routine notices,
	// because the useful line ("value is not boolean!", "Invalid octal
	// number create mask") has no fixed prefix. On success, only unknown
	// parameters count.
	var problems []string
	for _, l := range strings.Split(stderr.String(), "\n") {
		l = strings.TrimSpace(l)
		switch {
		case l == "",
			strings.HasPrefix(l, "Load smb config files from"),
			strings.HasPrefix(l, "Loaded services file OK"),
			strings.HasPrefix(l, "Ignoring unknown parameter"),
			strings.HasPrefix(l, "WARNING:"):
			continue
		case failed, strings.HasPrefix(l, "Unknown parameter encountered"):
			problems = append(problems, l)
		}
	}
	if failed && len(problems) == 0 {
		problems = append(problems, fmt.Sprintf("testparm exited with status %d", exitErr.ExitCode()))
	}
	if len(problems) > 0 {
		return &ValidationError{Problems: problems}
	}
	return nil
}
