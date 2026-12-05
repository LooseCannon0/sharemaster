package exports

import (
	"fmt"
	"net/netip"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// flagOptions are exports(5) options that take no value.
var flagOptions = map[string]bool{
	"secure": true, "insecure": true, "rw": true, "ro": true,
	"async": true, "sync": true, "wdelay": true, "no_wdelay": true,
	"hide": true, "nohide": true, "crossmnt": true,
	"subtree_check": true, "no_subtree_check": true,
	"secure_locks": true, "insecure_locks": true, "auth_nlm": true, "no_auth_nlm": true,
	"mp": true, "nordirplus": true, "pnfs": true, "no_pnfs": true, "security_label": true,
	"root_squash": true, "no_root_squash": true, "all_squash": true, "no_all_squash": true,
}

// valueOptions are exports(5) options of the form name=value.
var valueOptions = map[string]bool{
	"mountpoint": true, "mp": true, "fsid": true, "refer": true, "replicas": true,
	"sec": true, "anonuid": true, "anongid": true, "xprtsec": true,
}

// conflicts lists option pairs that cannot both be set.
var conflicts = [][2]string{
	{"ro", "rw"}, {"sync", "async"}, {"secure", "insecure"},
	{"subtree_check", "no_subtree_check"}, {"hide", "nohide"},
	{"wdelay", "no_wdelay"}, {"root_squash", "no_root_squash"},
	{"all_squash", "no_all_squash"}, {"secure_locks", "insecure_locks"},
	{"pnfs", "no_pnfs"},
}

var (
	hostnameRe = regexp.MustCompile(`^[A-Za-z0-9*?]([A-Za-z0-9*?.\-]*[A-Za-z0-9*?])?$`)
	netgroupRe = regexp.MustCompile(`^@[A-Za-z0-9_.\-]+$`)
)

// Check returns every problem found in e without touching the system. The
// path's existence is not checked here, because a missing folder may be
// created at Apply time.
func Check(e Export) []error {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }

	switch {
	case e.Path == "":
		add("path is required")
	case !filepath.IsAbs(e.Path):
		add("path %q must be absolute", e.Path)
	case filepath.Clean(e.Path) != e.Path:
		add("path %q is not clean; use %q", e.Path, filepath.Clean(e.Path))
	case e.Path == "/":
		add("exporting / is not allowed")
	}

	if len(e.Clients) == 0 {
		add("at least one client is required")
	}
	seen := map[string]bool{}
	for _, c := range e.Clients {
		if err := CheckHost(c.Host); err != nil {
			errs = append(errs, err)
		}
		if seen[c.Host] {
			add("client %q is listed twice", c.Host)
		}
		seen[c.Host] = true
		for _, err := range CheckOptions(append(append([]string{}, e.DefaultOptions...), c.Options...)) {
			add("%s: %v", c.Host, err)
		}
	}
	return errs
}

// CheckHost validates one client host specification.
func CheckHost(h string) error {
	switch {
	case h == "":
		return fmt.Errorf("client is empty")
	case h == "*":
		return nil
	case strings.HasPrefix(h, "gss/"):
		return nil
	case netgroupRe.MatchString(h):
		return nil
	}
	if strings.Contains(h, "/") {
		p, err := netip.ParsePrefix(h)
		if err != nil {
			// Old-style address/netmask, e.g. 192.168.1.0/255.255.255.0.
			addr, mask, _ := strings.Cut(h, "/")
			if _, err1 := netip.ParseAddr(addr); err1 == nil {
				if m, err2 := netip.ParseAddr(mask); err2 == nil && m.Is4() {
					return nil
				}
			}
			return fmt.Errorf("client %q is not a valid network (use e.g. 192.168.1.0/24)", h)
		}
		if p.Masked() != p {
			return fmt.Errorf("client %q has host bits set; did you mean %s?", h, p.Masked())
		}
		return nil
	}
	if _, err := netip.ParseAddr(h); err == nil {
		return nil
	}
	if looksNumeric(h) {
		return fmt.Errorf("client %q is not a valid IP address", h)
	}
	if !hostnameRe.MatchString(h) {
		return fmt.Errorf("client %q is not a valid hostname, IP, network, @netgroup or *", h)
	}
	return nil
}

func looksNumeric(s string) bool {
	return strings.Trim(s, "0123456789.") == ""
}

// CheckOptions validates an option list.
func CheckOptions(opts []string) []error {
	var errs []error
	set := map[string]bool{}
	for _, o := range opts {
		name, val, hasVal := strings.Cut(o, "=")
		switch {
		case hasVal && valueOptions[name]:
			if (name == "anonuid" || name == "anongid") && !isUint(val) {
				errs = append(errs, fmt.Errorf("%s must be a number, got %q", name, val))
			}
		case !hasVal && flagOptions[name]:
		case hasVal:
			errs = append(errs, fmt.Errorf("unknown option %q", name))
		default:
			errs = append(errs, fmt.Errorf("unknown option %q", o))
		}
		set[name] = true
	}
	for _, c := range conflicts {
		if set[c[0]] && set[c[1]] {
			errs = append(errs, fmt.Errorf("options %s and %s conflict", c[0], c[1]))
		}
	}
	return errs
}

func isUint(s string) bool {
	_, err := strconv.ParseUint(s, 10, 32)
	return err == nil
}
