package schema

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	commitA = "1111111111111111111111111111111111111111"
	commitB = "2222222222222222222222222222222222222222"
	commitC = "3333333333333333333333333333333333333333"
)

// goodDelivery is a delivery.json as Encode writes it: an umbrella, a leaf and a created leaf, in the three states.
const goodDelivery = `{
  "version": 1,
  "run": "20261225-100000-abc123",
  "repositories": [
    {
      "path": ".",
      "kind": "umbrella",
      "state": "pending",
      "reason": "the branch ygg/20261225-100000-abc123 is at another commit <moved & kept>",
      "branch": "ygg/20261225-100000-abc123",
      "base": "` + commitA + `",
      "landed": "` + commitB + `",
      "git_dir": "/work/demo/.git"
    },
    {
      "path": "engine/odin",
      "kind": "leaf",
      "state": "delivered",
      "branch": "ygg/20261225-100000-abc123",
      "base": "` + commitA + `",
      "landed": "` + commitB + `",
      "previous": "` + commitC + `",
      "git_dir": "/work/demo/.git/modules/engine/odin",
      "address": "https://host.example/odin.git",
      "pushed": "` + commitB + `",
      "pushed_at": "2026-12-25T10:00:00Z"
    },
    {
      "path": "engine/new",
      "kind": "leaf",
      "state": "kept",
      "reason": "the leaf is not checked out",
      "created": true,
      "branch": "ygg/20261225-100000-abc123",
      "base": "` + commitA + `",
      "landed": "` + commitB + `",
      "git_dir": "/copies/runs/20261225-100000-abc123/.git/modules/engine/new"
    }
  ]
}
`

// changed returns goodDelivery with one text replaced, and fails the test when the text is not in it exactly once.
func changed(t *testing.T, from, to string) string {
	t.Helper()
	if n := strings.Count(goodDelivery, from); n != 1 {
		t.Fatalf("goodDelivery holds %q %d times, want once", from, n)
	}
	return strings.Replace(goodDelivery, from, to, 1)
}

func TestDeliveryRoundTrip(t *testing.T) {
	const pendingReason = `      "reason": "the branch ygg/20261225-100000-abc123 is at another commit <moved & kept>",` + "\n"
	for name, doc := range map[string]string{
		"three repositories":          goodDelivery,
		"no repository":               "{\n  \"version\": 1,\n  \"run\": \"20261225-100000-abc123\",\n  \"repositories\": []\n}\n",
		"a pending with no reason":    changed(t, pendingReason, ""),
		"a delivered with a reason":   changed(t, `"state": "delivered",`, `"state": "delivered",`+"\n"+`      "reason": "your comments are not in it",`),
		"a single":                    changed(t, `"kind": "umbrella"`, `"kind": "single"`),
		"a commit id of SHA-256":      changed(t, `"previous": "`+commitC+`"`, `"previous": "`+strings.Repeat("3", 64)+`"`),
		"an ssh address with a user":  changed(t, "https://host.example/odin.git", "ssh://git@host.example:22/odin.git"),
		"an address in the scp form":  changed(t, "https://host.example/odin.git", "git@host.example:owner/odin.git"),
		"an address that is a folder": changed(t, "https://host.example/odin.git", "/srv/git/a%zz.git"),
	} {
		t.Run(name, func(t *testing.T) {
			d, err := ParseDelivery(DeliveryFile, []byte(doc))
			if err != nil {
				t.Fatalf("ParseDelivery() = %v", err)
			}
			out, err := d.Encode()
			if err != nil {
				t.Fatalf("Encode() = %v", err)
			}
			if string(out) != doc {
				t.Errorf("Encode() = %s\nwant the bytes that were read:\n%s", out, doc)
			}
		})
	}
}

// An address over http or https has no user part, since a token may stand there as the user name. Over ssh the user
// name is how the host is reached, and only a password is refused. The secret in each address is "word".
func TestDeliveryAddressUser(t *testing.T) {
	const good = "https://host.example/odin.git"
	for _, address := range []string{
		"https://word@host.example/r.git",
		"http://word@host.example/r.git",
		"HTTPS://word@host.example/r.git",
		"https://word:@host.example/r.git",
		"https://@host.example/r.git",
		"git+https://word@host.example/r.git",
		"ext::https://word@host.example/r.git",
		"https://word%40host.example/r.git",
		"https://word%40x@host.example/r.git",
		"https:///word@host.example/r.git",
		"https:/word@host.example/r.git",
		"ssh://git:word@host.example/r.git",
		"SSH://git:word@host.example/r.git",
		"ssh://git%3Aword@host.example/r.git",
	} {
		t.Run("refused "+address, func(t *testing.T) {
			err := refused(t, changed(t, good, address), "repositories[1].address")
			if err != nil && strings.Contains(strings.ReplaceAll(err.Error(), "password", ""), "word") {
				t.Errorf("the message holds the secret: %v", err)
			}
		})
	}
	for _, address := range []string{
		"ssh://git@host.example/r.git",
		"ssh+git://git@host.example:22/r.git",
		"git+ssh://git@host.example/r.git",
		"git@host.example:owner/r.git",
		"https://host.example:8443/r.git",
		"http://host.example/r.git",
		"git://host.example/r.git",
		"https://host.example/a@b.git",
		"https://host.example/a%40b.git",
		"https://host.example/a%b.git",
		"https://host.example/100% real.git",
		"file:///srv/100% real.git",
		"file:///srv/a@b.git",
		"ssh://git@host.example/100% real.git",
		"ssh://git@[::1]:22/r.git",
		"git@[::1]:r.git",
		"/srv/a::b.git",
		"../r.git",
		"/srv/a@b.git",
	} {
		t.Run("accepted "+address, func(t *testing.T) {
			if _, err := ParseDelivery(DeliveryFile, []byte(changed(t, good, address))); err != nil {
				t.Errorf("ParseDelivery() = %v", err)
			}
		})
	}
}

// What git would read as an option, or run a remote helper for (git-remote-foo for foo://, git-remote-HTTPS for HTTPS://), and a text that breaks a line, are no address.
func TestDeliveryAddressForm(t *testing.T) {
	for _, address := range []string{
		"--upload-pack=touch",
		"-oProxyCommand=touch:r.git",
		"ext::sh -c touch",
		"foo://host.example/r.git",
		"git+https://host.example/r.git",
		"HTTPS://host.example/r.git",
		"SSH://git@host.example/r.git",
		"://host.example/r.git",
		"::r.git",
		"ssh://-oProxyCommand=touch/r.git",
		"ssh://git@-oProxyCommand=touch/r.git",
		"ssh://-oProxyCommand=touch@host.example/r.git",
		"ssh://%2DoProxyCommand=touch/r.git",
		"ssh://%2DoProxyCommand=touch@host.example/r.git",
		"git@-oProxyCommand=touch:r.git",
		"[git@-oProxyCommand=touch:22]:r.git",
		"git@[-oProxyCommand=touch]:r.git",
		"[-oProxyCommand=touch@host.example:22]:r.git",
		`https://host.example/a\nb.git`,
		`https://host.example/a\r\nb.git`,
		`/srv/a\u0000b.git`,
		`git@host.example:a\u007fb.git`,
	} {
		t.Run(address, func(t *testing.T) {
			err := refused(t, changed(t, "https://host.example/odin.git", address), "repositories[1].address")
			if err != nil && (strings.Contains(err.Error(), "touch") || strings.Contains(err.Error(), "host.example")) {
				t.Errorf("the message repeats the address: %v", err)
			}
		})
	}
}

// A repeated key would let a value of the first list survive in the second, past the schema.
func TestDeliveryRefusesARepeatedKey(t *testing.T) {
	first := `"repositories": [{"path": "--all", "previous": "--all", "pushed": "--mirror", "created": true, "address": "https://word@host.example/r.git"}],
  "repositories": [`
	refused(t, changed(t, `"repositories": [`, first), "repositories")
	err := refusedParse(t, changed(t, `"address": "https://host.example/odin.git"`,
		`"address": "https://word@host.example/r.git", "address": "https://host.example/odin.git"`), "/repositories/1: key address appears twice")
	if err != nil && strings.Contains(err.Error(), "word") {
		t.Errorf("the message holds the secret: %v", err)
	}
}

// parseJSON decodes the value that the schema judged, so nothing can be in the struct that the schema did not see; and
// each of its readers refuses a repeated key at any depth, also one that is spelt with an escape.
func TestParseJSONRefusesARepeatedKey(t *testing.T) {
	for name, c := range map[string]struct{ from, to, at string }{
		"at the top": {`"suite":"v1"`, `"suite":"v0","suite":"v1"`, "(document): key suite appears"},
		"in a list":  {`"kind":"pass-to-pass"`, `"kind":"flaky","kind":"pass-to-pass"`, "/scenarios/1: key kind appears"},
		"escaped":    {`"suite":"v1"`, `"\u0073uite":"v0","suite":"v1"`, "(document): key suite appears"},
	} {
		doc := strings.Replace(goodManifest, c.from, c.to, 1)
		if _, err := ParseSuite([]byte(doc)); err == nil || !strings.Contains(err.Error(), c.at) {
			t.Errorf("%s: ParseSuite() = %v; want a refusal that names %s", name, err, c.at)
		}
	}
	if _, err := ParseScore([]byte(`{"schema":"ygg.score/v1","schema":"ygg.score/v1"}`)); err == nil || !strings.Contains(err.Error(), "(document): key schema appears twice") {
		t.Errorf("ParseScore() = %v; want a refusal that names /schema", err)
	}
}

func TestDeliveryRefusals(t *testing.T) {
	landed := `"landed": "` + commitB + `",
      "git_dir": "/work/demo/.git"`
	base := `"base": "` + commitA + `",
      "landed": "` + commitB + `",
      "previous"`
	branch := `"state": "delivered",
      "branch": "ygg/20261225-100000-abc123"`
	for name, c := range map[string]struct {
		from, to string
		key      string // what the message names beside the file
	}{
		"version 2":                    {`"version": 1`, `"version": 2`, "/version"},
		"an unknown key at the top":    {`"version": 1`, `"version": 1, "extra": 1`, "extra"},
		"an unknown key in an entry":   {`"created": true`, `"created": true, "extra": 1`, "extra"},
		"no list":                      {`"repositories": [`, `"repositories": null, "x": [`, "/repositories"},
		"two entries for one path":     {`"path": "engine/new"`, `"path": "engine/odin"`, "repositories[2].path"},
		"kind repo":                    {`"kind": "umbrella"`, `"kind": "repo"`, "/repositories/0/kind"},
		"state done":                   {`"state": "delivered"`, `"state": "done"`, "/repositories/1/state"},
		"kept with no reason":          {`      "reason": "the leaf is not checked out",` + "\n", "", "reason"},
		"kept with an empty reason":    {`"the leaf is not checked out"`, `""`, "/repositories/2/reason"},
		"a previous of 12 digits":      {commitC, commitC[:12], "/repositories/1/previous"},
		"a landed of 12 digits":        {landed, strings.Replace(landed, commitB, commitB[:12], 1), "/repositories/0/landed"},
		"a pushed of 12 digits":        {`"pushed": "` + commitB, `"pushed": "` + commitB[:12], "/repositories/1/pushed"},
		"a relative git_dir":           {`"/work/demo/.git"`, `"demo/.git"`, "/repositories/0/git_dir"},
		"a git_dir with a line break":  {`"/work/demo/.git"`, `"/work/a\nb/.git"`, "repositories[0].git_dir"},
		"a git_dir with a NUL":         {`"/work/demo/.git"`, `"/work/a\u0000b/.git"`, "repositories[0].git_dir"},
		"a previous of zeros":          {commitC, strings.Repeat("0", 40), "/repositories/1/previous"},
		"a previous of 64 zeros":       {commitC, strings.Repeat("0", 64), "/repositories/1/previous"},
		"a landed of zeros":            {landed, strings.Replace(landed, commitB, strings.Repeat("0", 40), 1), "/repositories/0/landed"},
		"a base of zeros":              {base, strings.Replace(base, commitA, strings.Repeat("0", 40), 1), "/repositories/1/base"},
		"a pushed of zeros":            {`"pushed": "` + commitB, `"pushed": "` + strings.Repeat("0", 40), "/repositories/1/pushed"},
		"a run that is no run id":      {`"run": "20261225-100000-abc123"`, `"run": "--all"`, "/run"},
		"a run that is another run":    {`"run": "20261225-100000-abc123"`, `"run": "20261225-100000-abc124"`, "repositories[0].branch"},
		"another branch":               {branch, strings.Replace(branch, "ygg/", "", 1), "repositories[1].branch"},
		"a branch that is an option":   {branch, strings.Replace(branch, "ygg/20261225-100000-abc123", "--mirror", 1), "repositories[1].branch"},
		"a path outside the project":   {`"path": "engine/odin"`, `"path": "../x"`, "/repositories/1/path"},
		"an umbrella with a leaf path": {`"path": "."`, `"path": "engine"`, "/repositories/0/path"},
		"a leaf at the project":        {`"path": "engine/odin"`, `"path": "."`, "/repositories/1/path"},
		"pushed without pushed_at":     {",\n" + `      "pushed_at": "2026-12-25T10:00:00Z"`, "", "pushed_at"},
		"pushed_at without pushed":     {`      "pushed": "` + commitB + `",` + "\n", "", "pushed"},
		"pushed_at of no date":         {"2026-12-25T10:00:00Z", "2026-13-25T10:00:00Z", "repositories[1].pushed_at"},
	} {
		t.Run(name, func(t *testing.T) {
			refused(t, changed(t, c.from, c.to), c.key)
		})
	}
	t.Run("a single with a leaf path", func(t *testing.T) {
		refused(t, strings.Replace(changed(t, `"path": "."`, `"path": "engine"`), `"umbrella"`, `"single"`, 1), "/repositories/0/path")
	})
	t.Run("a second document", func(t *testing.T) { refused(t, goodDelivery+goodDelivery, "") })
}

// The message of an address that holds a password names the key and never the password, also when the address cannot
// be read as one.
func TestDeliveryRefusalsHideThePassword(t *testing.T) {
	for _, address := range []string{
		"https://user:word@host.example/r.git",
		"ssh://user:word@host.example/r.git",
		"https://:word@host.example/r.git",
		"https://user:word%zz@host.example/r.git",
		"https://user:word/x@host.example/r.git",
		"ext::https://user:word@host.example/r.git",
	} {
		t.Run(address, func(t *testing.T) {
			err := refused(t, changed(t, "https://host.example/odin.git", address), "repositories[1].address")
			if err != nil && strings.Contains(strings.ReplaceAll(err.Error(), "password", ""), "word") {
				t.Errorf("the message holds the password: %v", err)
			}
		})
	}
}

// refused checks that ParseDelivery refuses doc with the file and the key in its message, and that Encode refuses the
// same delivery where Go can hold it.
func refused(t *testing.T, doc, key string) error {
	t.Helper()
	err := refusedParse(t, doc, key)
	var d Delivery
	dec := json.NewDecoder(strings.NewReader(doc))
	dec.DisallowUnknownFields()
	if dec.Decode(&d) == nil && !dec.More() {
		if out, err := d.Encode(); err == nil {
			t.Errorf("Encode() = %s, want a refusal", out)
		}
	}
	return err
}

// refusedParse checks the refusal of ParseDelivery alone, for a document that Go decodes to a good delivery.
func refusedParse(t *testing.T, doc, key string) error {
	t.Helper()
	const file = "/copies/runs/r/.factory/runs/r/delivery.json"
	_, err := ParseDelivery(file, []byte(doc))
	if err == nil {
		t.Error("ParseDelivery() = nil, want a refusal")
		return nil
	}
	if !strings.Contains(err.Error(), file) || !strings.Contains(err.Error(), key) {
		t.Errorf("ParseDelivery() = %v; want a message with %s and %s", err, file, key)
	}
	return err
}

// A name that is not UTF-8 has no form in JSON: Encode refuses it, and does not write another folder.
func TestDeliveryRefusesWhatJSONCannotHold(t *testing.T) {
	d, err := ParseDelivery(DeliveryFile, []byte(goodDelivery))
	if err != nil {
		t.Fatal(err)
	}
	if out, err := (&Delivery{Version: 1, Run: d.Run}).Encode(); err == nil {
		t.Errorf("Encode() with a nil list = %s, want a refusal", out)
	}
	d.Repositories[0].GitDir = "/work/\xff/.git"
	if out, err := d.Encode(); err == nil {
		t.Errorf("Encode() = %s, want a refusal", out)
	}
}

func TestTheArchitecturePageNamesTheDelivery(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("..", "docs", "architecture.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"`" + DeliveryFile + "`", "`delivery.schema.json`", "`undelivered`"} {
		if !strings.Contains(string(page), want) {
			t.Errorf("docs/architecture.md does not mention %s", want)
		}
	}
}

func TestRunListNamesAnUndeliveredRun(t *testing.T) {
	const without = `{"project":"/work/demo","runs":[{"id":"20261208-100000-def456","graph":"software","graph_version":"1.0.0","status":"done","state":"done","created":"2026-12-08T10:00:00Z","updated":"2026-12-08T11:00:00Z","live":false}]}`
	with := strings.Replace(without, `"live":false`, `"live":false,"undelivered":"ygg run resume 20261208-100000-def456"`, 1)
	for name, doc := range map[string]string{"with": with, "without": without} {
		list, err := Decode[RunList](ContractRunList, []byte(doc))
		if err != nil {
			t.Errorf("%s: Decode() = %v", name, err)
			continue
		}
		out, err := json.Marshal(list)
		if err != nil || string(out) != doc {
			t.Errorf("%s: written again = %s, %v; want %s", name, out, err, doc)
		}
	}
	for name, doc := range map[string]string{
		"an empty command": strings.Replace(with, `"ygg run resume 20261208-100000-def456"`, `""`, 1),
		"an error entry":   `{"project":"/work/demo","runs":[{"id":"x","error":"not a run id","undelivered":"ygg run resume x"}]}`,
	} {
		if err := Validate(ContractRunList, []byte(doc)); err == nil {
			t.Errorf("%s: Validate() = nil, want a refusal", name)
		}
	}
}
