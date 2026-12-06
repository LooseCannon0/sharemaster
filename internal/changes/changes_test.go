package changes

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/LooseCannon0/sharemaster/internal/backup"
	"github.com/LooseCannon0/sharemaster/internal/devdata"
	"github.com/LooseCannon0/sharemaster/internal/exports"
	"github.com/LooseCannon0/sharemaster/internal/platform"
	"github.com/LooseCannon0/sharemaster/internal/sambaconf"
	"github.com/LooseCannon0/sharemaster/internal/sysops"
)

type fixture struct {
	env   Env
	rec   *sysops.Recorder
	stock map[string]string
}

func setup(t *testing.T) *fixture { return setupRelease(t, devdata.Ubuntu24) }

func setupRelease(t *testing.T, release string) *fixture {
	t.Helper()
	etc, err := devdata.Install(t.TempDir(), release)
	if err != nil {
		t.Fatal(err)
	}
	rec := &sysops.Recorder{}
	f := &fixture{
		rec: rec,
		env: Env{
			Family:   devdata.Family(release),
			Paths:    PathsUnder(etc),
			Run:      rec,
			Testparm: func(string) error { return nil },
			Now:      func() time.Time { return time.Date(2026, 12, 5, 14, 32, 7, 0, time.Local) },
		},
		stock: map[string]string{},
	}
	p := f.env.Paths
	for _, path := range []string{p.SmbConf, p.Exports, p.NFSConf} {
		data, _ := os.ReadFile(path)
		f.stock[path] = string(data)
	}
	return f
}

func (f *fixture) read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func addShare(q *Queue) {
	q.Add(Change{
		Summary: "Add Samba share [media]",
		Edit: func(c *Configs) error {
			return c.Samba.PutShare("", sambaconf.Share{Name: "media", Path: "/srv/media", Browseable: true, ValidUsers: "alice"})
		},
		Actions: []sysops.Action{
			sysops.CreateUser{Name: "alice", UID: 1001},
			sysops.MakeDir{Path: "/srv/media", Owner: "alice", Group: "alice", Mode: "2775"},
		},
	})
}

func addExport(q *Queue, path string, opts ...string) {
	q.Add(Change{
		Summary: "Add NFS export " + path,
		Edit: func(c *Configs) error {
			return c.Exports.Put("", exports.Export{Path: path, Clients: []exports.Client{{Host: "192.168.1.0/24", Options: opts}}})
		},
	})
}

func TestQueue(t *testing.T) {
	var q Queue
	a := q.Add(Change{Summary: "a"})
	b := q.Add(Change{Summary: "b"})
	q.Add(Change{Summary: "c"})
	q.Remove(b)
	got := []string{}
	for _, c := range q.Items() {
		got = append(got, c.Summary)
	}
	if strings.Join(got, ",") != "a,c" || q.Len() != 2 || a != 1 {
		t.Fatalf("queue = %v", got)
	}
	q.Clear()
	if q.Len() != 0 {
		t.Fatal("clear failed")
	}
}

func TestPlanDoesNotTouchSystem(t *testing.T) {
	f := setup(t)
	var q Queue
	addShare(&q)
	addExport(&q, "/srv/media", "rw", "sync", "no_subtree_check")
	plan, err := BuildPlan(&q, f.env)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Problems) != 0 {
		t.Fatalf("problems: %v", plan.Problems)
	}
	if len(plan.Files) != 2 || !plan.ReloadSamba || !plan.ReexportNFS || plan.RestartNFS {
		t.Fatalf("plan = %+v", plan)
	}
	if !strings.Contains(plan.Files[0].Diff, "+[media]") || !strings.Contains(plan.Files[1].Diff, "+/srv/media 192.168.1.0/24(rw,sync,no_subtree_check)") {
		t.Fatalf("diffs:\n%s\n%s", plan.Files[0].Diff, plan.Files[1].Diff)
	}
	if len(plan.Before) != 2 || len(f.rec.Calls) != 0 {
		t.Fatal("planning must not run commands")
	}
	for path, orig := range f.stock {
		if f.read(t, path) != orig {
			t.Fatalf("planning modified %s", path)
		}
	}
}

func TestApplySuccess(t *testing.T) {
	f := setup(t)
	var q Queue
	addShare(&q)
	addExport(&q, "/srv/media", "rw", "sync", "no_subtree_check")
	q.Add(Change{Summary: "NFSv3 off", Edit: func(c *Configs) error { return c.NFS.SetVersions(false, true) }})

	plan, _ := BuildPlan(&q, f.env)
	res := Apply(plan, f.env)
	if res.Failed {
		t.Fatalf("apply failed: %+v", res.Steps)
	}
	want := []string{
		"groupadd --gid 1001 -- alice",
		"useradd --no-create-home --shell /usr/sbin/nologin --uid 1001 --gid 1001 -- alice",
		"mkdir -p -- /srv/media",
		"chown -- alice:alice /srv/media",
		"chmod -- 2775 /srv/media",
		"systemctl try-reload-or-restart smbd.service",
		"systemctl try-restart nfs-server.service rpc-statd.service",
		"exportfs -ra",
	}
	if got := f.rec.Commands(); !slices.Equal(got, want) {
		t.Fatalf("commands:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !strings.Contains(f.read(t, f.env.Paths.SmbConf), "[media]") {
		t.Fatal("smb.conf not written")
	}
	if !strings.Contains(f.read(t, f.env.Paths.NFSConf), "vers3=n") {
		t.Fatal("nfs.conf not written")
	}
	for _, p := range []string{f.env.Paths.SmbConf, f.env.Paths.Exports, f.env.Paths.NFSConf} {
		b := backup.Name(p, f.env.Now())
		if f.read(t, b) != f.stock[p] {
			t.Errorf("backup %s does not hold the old content", b)
		}
	}
}

// On Alpine the account is made with busybox, services are reloaded with
// OpenRC, and nfs.conf (which Alpine does not ship) is created.
func TestApplyAlpine(t *testing.T) {
	f := setupRelease(t, devdata.Alpine)
	var q Queue
	q.Add(Change{
		Summary: "Add Samba share [media]",
		Edit: func(c *Configs) error {
			return c.Samba.PutShare("", sambaconf.Share{Name: "media", Path: "/srv/media", Browseable: true, ValidUsers: "alice"})
		},
		Actions: []sysops.Action{sysops.CreateUser{Name: "alice", UID: 1001, Family: platform.Alpine}},
	})
	addExport(&q, "/srv/media", "rw", "sync", "no_subtree_check")
	q.Add(Change{Summary: "NFSv3 off", Edit: func(c *Configs) error { return c.NFS.SetVersions(false, true) }})

	plan, _ := BuildPlan(&q, f.env)
	if len(plan.Files) != 3 || !plan.Files[2].New || plan.Files[0].New {
		t.Fatalf("files: %+v", plan.Files)
	}
	res := Apply(plan, f.env)
	if res.Failed {
		t.Fatalf("apply failed: %+v", res.Steps)
	}
	want := []string{
		"addgroup -g 1001 -- alice",
		"adduser -D -H -s /sbin/nologin -u 1001 -G alice -- alice",
		"rc-service --ifstarted samba reload",
		"rc-service nfs status", // the recorder says it is running
		"rc-service nfs stop",
		"rc-service --ifstarted rpc.statd restart",
		"rc-service nfs start",
		"exportfs -ra",
	}
	if got := f.rec.Commands(); !slices.Equal(got, want) {
		t.Fatalf("commands:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	info, err := os.Stat(f.env.Paths.NFSConf)
	if err != nil || info.Mode().Perm() != 0o644 {
		t.Fatalf("nfs.conf: %v %v", info, err)
	}
	if got := f.read(t, f.env.Paths.NFSConf); got != "[nfsd]\nvers3=n\nvers4=y\n" {
		t.Fatalf("nfs.conf:\n%s", got)
	}
	if bs, _ := backup.List(f.env.Paths.NFSConf); len(bs) != 0 {
		t.Errorf("a new file has nothing to back up: %v", bs)
	}
}

func TestAlpineNFSStoppedIsNotStarted(t *testing.T) {
	f := setupRelease(t, devdata.Alpine)
	f.rec.Fail = func(c sysops.Call) error {
		if c.String() == "rc-service nfs status" {
			return errors.New("exit status 3")
		}
		return nil
	}
	var q Queue
	q.Add(Change{Summary: "NFSv3 off", Edit: func(c *Configs) error { return c.NFS.SetVersions(false, true) }})
	plan, _ := BuildPlan(&q, f.env)
	if res := Apply(plan, f.env); res.Failed {
		t.Fatalf("apply failed: %+v", res.Steps)
	}
	want := []string{"rc-service nfs status", "rc-service --ifstarted rpc.statd restart", "exportfs -ra"}
	if got := f.rec.Commands(); !slices.Equal(got, want) {
		t.Fatalf("commands: %q", got)
	}
}

func TestNewFileRemovedOnRollback(t *testing.T) {
	f := setupRelease(t, devdata.Alpine)
	f.rec.Fail = func(c sysops.Call) error {
		if c.Name == "exportfs" {
			return errors.New("exportfs: failed")
		}
		return nil
	}
	var q Queue
	q.Add(Change{Summary: "NFSv3 off", Edit: func(c *Configs) error { return c.NFS.SetVersions(false, true) }})
	plan, _ := BuildPlan(&q, f.env)
	res := Apply(plan, f.env)
	if !res.Failed || !res.RolledBack {
		t.Fatalf("expected rollback: %+v", res.Steps)
	}
	if _, err := os.Stat(f.env.Paths.NFSConf); !os.IsNotExist(err) {
		t.Fatalf("nfs.conf should be gone again: %v", err)
	}
}

func TestNewFileCreatedMeanwhileIsStale(t *testing.T) {
	f := setupRelease(t, devdata.Alpine)
	var q Queue
	q.Add(Change{Summary: "NFSv3 off", Edit: func(c *Configs) error { return c.NFS.SetVersions(false, true) }})
	plan, _ := BuildPlan(&q, f.env)
	os.WriteFile(f.env.Paths.NFSConf, []byte("[nfsd]\nthreads=16\n"), 0o644)
	res := Apply(plan, f.env)
	if !res.Failed || !errors.Is(res.Steps[len(res.Steps)-1].Err, ErrStale) {
		t.Fatalf("expected stale: %+v", res.Steps)
	}
	if f.read(t, f.env.Paths.NFSConf) != "[nfsd]\nthreads=16\n" {
		t.Fatal("someone else's nfs.conf was overwritten")
	}
}

func TestReloadFailureRollsBack(t *testing.T) {
	f := setup(t)
	f.rec.Fail = func(c sysops.Call) error {
		if c.Name == "exportfs" {
			return errors.New("exportfs: bad export")
		}
		return nil
	}
	var q Queue
	addShare(&q)
	addExport(&q, "/srv/media", "rw", "sync", "no_subtree_check")
	plan, _ := BuildPlan(&q, f.env)
	res := Apply(plan, f.env)
	if !res.Failed || !res.RolledBack {
		t.Fatalf("expected rollback: %+v", res)
	}
	for path, orig := range f.stock {
		if f.read(t, path) != orig {
			t.Errorf("%s not restored", path)
		}
	}
	if len(res.Partial) != 2 {
		t.Errorf("created user and folder should be reported as not undone: %v", res.Partial)
	}
	cmds := f.rec.Commands()
	if n := strings.Count(strings.Join(cmds, "\n"), "systemctl try-reload-or-restart smbd.service"); n != 2 {
		t.Errorf("smbd should be reloaded again after restore, got %d reloads", n)
	}
}

func TestBeforeActionFailureStopsEarly(t *testing.T) {
	f := setup(t)
	f.rec.Fail = func(c sysops.Call) error {
		if c.Name == "useradd" {
			return errors.New("useradd: user 'alice' already exists")
		}
		return nil
	}
	var q Queue
	addShare(&q)
	plan, _ := BuildPlan(&q, f.env)
	res := Apply(plan, f.env)
	if !res.Failed || res.RolledBack {
		t.Fatalf("res = %+v", res)
	}
	if f.read(t, f.env.Paths.SmbConf) != f.stock[f.env.Paths.SmbConf] {
		t.Fatal("config must not be written when a user cannot be created")
	}
	// groupadd, the failing useradd, then the cleanup groupdel; nothing else.
	if got := f.rec.Commands(); len(got) != 3 || got[2] != "groupdel -- alice" {
		t.Fatalf("nothing should run after the failure: %v", got)
	}
}

func TestValidationBlocksApply(t *testing.T) {
	f := setup(t)
	f.env.Testparm = func(string) error {
		return &sambaconf.ValidationError{Problems: []string{`Unknown parameter encountered: "bogus"`}}
	}
	var q Queue
	addShare(&q)
	addExport(&q, "relative/path", "rw", "turbo")
	plan, _ := BuildPlan(&q, f.env)
	joined := strings.Join(plan.Problems, "\n")
	for _, want := range []string{"bogus", "must be absolute", `unknown option "turbo"`} {
		if !strings.Contains(joined, want) {
			t.Errorf("problems missing %q:\n%s", want, joined)
		}
	}
	res := Apply(plan, f.env)
	if !res.Failed || len(f.rec.Calls) != 0 {
		t.Fatal("a plan with problems must not run anything")
	}
}

func TestStaleFileRefused(t *testing.T) {
	f := setup(t)
	var q Queue
	addExport(&q, "/srv/a", "ro")
	plan, _ := BuildPlan(&q, f.env)
	os.WriteFile(f.env.Paths.Exports, []byte("/srv/handmade *(ro)\n"), 0o644)
	res := Apply(plan, f.env)
	if !res.Failed || !errors.Is(res.Steps[len(res.Steps)-1].Err, ErrStale) {
		t.Fatalf("expected stale error: %+v", res.Steps)
	}
	if f.read(t, f.env.Paths.Exports) != "/srv/handmade *(ro)\n" {
		t.Fatal("hand edit was overwritten")
	}
}

func TestEditErrorBecomesProblem(t *testing.T) {
	f := setup(t)
	var q Queue
	q.Add(Change{Summary: "Delete share [ghost]", Edit: func(c *Configs) error { return c.Samba.DeleteShare("ghost") }})
	plan, _ := BuildPlan(&q, f.env)
	if len(plan.Problems) != 1 || !strings.Contains(plan.Problems[0], "Delete share [ghost]") {
		t.Fatalf("problems = %v", plan.Problems)
	}
}

func TestBackupsPrunedToFive(t *testing.T) {
	f := setup(t)
	for i := range 7 {
		f.env.Now = func() time.Time { return time.Date(2026, 12, 5, 14, i, 0, 0, time.Local) }
		var q Queue
		addExport(&q, "/srv/e"+string(rune('a'+i)), "ro")
		plan, _ := BuildPlan(&q, f.env)
		if res := Apply(plan, f.env); res.Failed {
			t.Fatalf("apply %d failed: %+v", i, res.Steps)
		}
	}
	list, _ := backup.List(f.env.Paths.Exports)
	if len(list) != backup.Keep {
		t.Fatalf("%d backups kept, want %d", len(list), backup.Keep)
	}
}

func TestSharedActionsRunOnce(t *testing.T) {
	f := setup(t)
	env := f.env
	q := &Queue{}
	nas := sysops.CreateUser{Name: "nas", UID: 1001}
	pw := sysops.SambaPassword{Name: "nas", Password: "pw1"}
	q.Add(Change{Summary: "a", Edit: func(*Configs) error { return nil },
		Actions: []sysops.Action{nas, sysops.MakeDir{Path: "/srv/a"}, pw}})
	q.Add(Change{Summary: "b", Edit: func(*Configs) error { return nil },
		Actions: []sysops.Action{nas, sysops.MakeDir{Path: "/srv/b"}, pw,
			sysops.SambaPassword{Name: "nas", Password: "pw2"}}})
	plan, err := BuildPlan(q, env)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, a := range append(plan.Before, plan.After...) {
		got = append(got, a.Describe())
	}
	want := []string{nas.Describe(), "Create folder /srv/a", "Create folder /srv/b",
		`Set Samba password for "nas"`, `Set Samba password for "nas"`}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q", got)
	}
}
