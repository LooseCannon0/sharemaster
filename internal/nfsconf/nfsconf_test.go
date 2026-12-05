package nfsconf

import (
	"os"
	"strings"
	"testing"
)

func loadStock(t *testing.T, rel string) (*Config, string) {
	t.Helper()
	data, err := os.ReadFile("../devdata/stock/nfs.conf.ubuntu" + rel)
	if err != nil {
		t.Fatal(err)
	}
	return Parse(string(data)), string(data)
}

func TestStockDefaults(t *testing.T) {
	for _, rel := range []string{"2404", "2604"} {
		c, orig := loadStock(t, rel)
		if c.String() != orig {
			t.Fatalf("%s: round trip changed file", rel)
		}
		if v3, v4 := c.Versions(); !v3 || !v4 {
			t.Errorf("%s: stock should have v3 and v4 on, got %v %v", rel, v3, v4)
		}
		if p := c.Ports(); p != (Ports{}) {
			t.Errorf("%s: stock ports should be unset, got %+v", rel, p)
		}
	}
}

func TestSetVersionsPinsPorts(t *testing.T) {
	for _, rel := range []string{"2404", "2604"} {
		c, _ := loadStock(t, rel)
		if err := c.SetVersions(true, false); err != nil {
			t.Fatal(err)
		}
		if v3, v4 := c.Versions(); !v3 || v4 {
			t.Errorf("%s: versions = %v %v", rel, v3, v4)
		}
		if p := c.Ports(); p != PinnedPorts {
			t.Errorf("%s: ports = %+v", rel, p)
		}
		out := c.String()
		for _, want := range []string{
			"[lockd]\n# port=0\nport=32767\n# udp-port=0\nudp-port=32767\n",
			"# port=0\nport=20048\n",
			"[statd]\n# debug=0\n# port=0\nport=32765\n# outgoing-port=0\noutgoing-port=32766\n",
			"# vers3=y\nvers3=y\n# vers4=y\nvers4=n\n",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: missing %q", rel, want)
			}
		}
		// Re-reading gives the same result, and setting again changes nothing.
		again := Parse(out)
		_ = again.SetVersions(true, false)
		if again.String() != out {
			t.Errorf("%s: SetVersions is not idempotent", rel)
		}
	}
}

func TestV4OnlyLeavesPortsAlone(t *testing.T) {
	c, _ := loadStock(t, "2404")
	if err := c.SetVersions(false, true); err != nil {
		t.Fatal(err)
	}
	if p := c.Ports(); p != (Ports{}) {
		t.Errorf("v4-only should not pin ports, got %+v", p)
	}
}

func TestNoVersionRefused(t *testing.T) {
	c, orig := loadStock(t, "2404")
	if err := c.SetVersions(false, false); err != ErrNoVersion {
		t.Fatalf("err = %v", err)
	}
	if c.String() != orig {
		t.Fatal("a refused change must not modify the file")
	}
}

func TestBooleanSpellings(t *testing.T) {
	c := Parse("[nfsd]\nvers3 = Off\nVERS4=\"yes\"\n")
	if v3, v4 := c.Versions(); v3 || !v4 {
		t.Errorf("got %v %v", v3, v4)
	}
}
