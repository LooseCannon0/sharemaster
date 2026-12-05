package exports

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestStockRoundTrip(t *testing.T) {
	for _, rel := range []string{"2404", "2604"} {
		data, err := os.ReadFile("../devdata/stock/exports.ubuntu" + rel)
		if err != nil {
			t.Fatal(err)
		}
		f := Parse(string(data))
		if f.String() != string(data) {
			t.Fatalf("%s: round trip changed file", rel)
		}
		if n := len(f.Exports()); n != 0 {
			t.Fatalf("%s: stock file has only comments, got %d exports", rel, n)
		}
	}
}

func TestParseVariants(t *testing.T) {
	in := `# comment
/srv/a 192.168.1.0/24(rw,sync,no_subtree_check) host2(ro)
/srv/b	-ro,sync *.example.com @trusted
"/srv/with space" *(ro)
/srv/oct\040al 10.0.0.1(rw) \
    10.0.0.2(ro)
/srv/bad host (rw)
`
	f := Parse(in)
	if f.String() != in {
		t.Fatal("round trip changed file")
	}
	got := f.Exports()
	want := []Export{
		{Path: "/srv/a", Clients: []Client{
			{Host: "192.168.1.0/24", Options: []string{"rw", "sync", "no_subtree_check"}},
			{Host: "host2", Options: []string{"ro"}}}},
		{Path: "/srv/b", DefaultOptions: []string{"ro", "sync"}, Clients: []Client{
			{Host: "*.example.com"}, {Host: "@trusted"}}},
		{Path: "/srv/with space", Clients: []Client{{Host: "*", Options: []string{"ro"}}}},
		{Path: "/srv/oct al", Clients: []Client{
			{Host: "10.0.0.1", Options: []string{"rw"}}, {Host: "10.0.0.2", Options: []string{"ro"}}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	probs := f.Problems()
	if len(probs) != 1 || probs[0].Line != 7 || !strings.Contains(probs[0].Err.Error(), "space") {
		t.Fatalf("problems = %+v", probs)
	}
}

func TestPutEditDelete(t *testing.T) {
	data, _ := os.ReadFile("../devdata/stock/exports.ubuntu2404")
	f := Parse(string(data))
	e := Export{Path: "/srv/media", Clients: []Client{
		{Host: "192.168.1.0/24", Options: []string{"rw", "sync", "no_subtree_check", "root_squash", "secure"}}}}
	if err := f.Put("", e); err != nil {
		t.Fatal(err)
	}
	if err := f.Put("", e); err == nil {
		t.Fatal("duplicate path should fail")
	}
	if !strings.HasSuffix(f.String(), "\n/srv/media 192.168.1.0/24(rw,sync,no_subtree_check,root_squash,secure)\n") {
		t.Fatalf("unexpected tail: %q", f.String())
	}

	e2 := Export{Path: "/srv/movies", Clients: []Client{{Host: "*", Options: []string{"ro"}}}}
	if err := f.Put("/srv/media", e2); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.Get("/srv/media"); ok {
		t.Fatal("old path still present")
	}
	if err := f.Delete("/srv/movies"); err != nil {
		t.Fatal(err)
	}
	if f.String() != string(data) {
		t.Fatal("add, edit, delete should restore the stock file")
	}
}

func TestEditKeepsPosition(t *testing.T) {
	f := Parse("/a *(ro)\n# middle\n/b *(ro)\n")
	if err := f.Put("/a", Export{Path: "/a", Clients: []Client{{Host: "h", Options: []string{"rw"}}}}); err != nil {
		t.Fatal(err)
	}
	if got := f.String(); got != "/a h(rw)\n# middle\n/b *(ro)\n" {
		t.Fatalf("got %q", got)
	}
}

func TestFormatQuotesSpecialPaths(t *testing.T) {
	e := Export{Path: "/srv/my files", Clients: []Client{{Host: "*", Options: []string{"ro"}}}}
	line := Format(e)
	if line != `/srv/my\040files *(ro)` {
		t.Fatalf("got %q", line)
	}
	if back := Parse(line).Exports(); len(back) != 1 || back[0].Path != e.Path {
		t.Fatalf("did not parse back: %+v", back)
	}
}

func TestCheck(t *testing.T) {
	good := Export{Path: "/srv/a", Clients: []Client{
		{Host: "192.168.1.0/24", Options: []string{"rw", "sync", "no_subtree_check", "all_squash", "anonuid=1000", "anongid=1000"}},
		{Host: "10.0.0.0/255.0.0.0", Options: []string{"ro"}},
		{Host: "*.lan"}, {Host: "@group"}, {Host: "fe80::/64"}, {Host: "nas01"}, {Host: "*"},
	}}
	if errs := Check(good); len(errs) != 0 {
		t.Fatalf("good export flagged: %v", errs)
	}

	cases := map[string]Export{
		"relative path":    {Path: "srv", Clients: []Client{{Host: "*"}}},
		"unclean path":     {Path: "/srv//a/", Clients: []Client{{Host: "*"}}},
		"root":             {Path: "/", Clients: []Client{{Host: "*"}}},
		"no clients":       {Path: "/srv"},
		"bad cidr":         {Path: "/srv", Clients: []Client{{Host: "192.168.1.0/33"}}},
		"host bits":        {Path: "/srv", Clients: []Client{{Host: "192.168.1.5/24"}}},
		"bad ip":           {Path: "/srv", Clients: []Client{{Host: "192.168.1.300"}}},
		"bad hostname":     {Path: "/srv", Clients: []Client{{Host: "bad_host!"}}},
		"unknown option":   {Path: "/srv", Clients: []Client{{Host: "*", Options: []string{"rw", "turbo"}}}},
		"conflict":         {Path: "/srv", Clients: []Client{{Host: "*", Options: []string{"ro", "rw"}}}},
		"bad anonuid":      {Path: "/srv", Clients: []Client{{Host: "*", Options: []string{"anonuid=bob"}}}},
		"duplicate host":   {Path: "/srv", Clients: []Client{{Host: "a"}, {Host: "a"}}},
		"default+conflict": {Path: "/srv", DefaultOptions: []string{"sync"}, Clients: []Client{{Host: "*", Options: []string{"async"}}}},
	}
	for name, e := range cases {
		if errs := Check(e); len(errs) == 0 {
			t.Errorf("%s: expected a problem", name)
		}
	}
}
