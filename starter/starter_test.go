package starter

import (
	"bytes"
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/ouroboric-dev/gungnir/schema"
	"go.yaml.in/yaml/v3"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata/golden")

const (
	pgImage  = "docker.io/library/postgres:18.4@sha256:1111111111111111111111111111111111111111111111111111111111111111"
	s3Image  = "docker.io/chrislusf/seaweedfs:4.45@sha256:2222222222222222222222222222222222222222222222222222222222222222"
	goImage  = "mcr.microsoft.com/devcontainers/go:1.26@sha256:3333333333333333333333333333333333333333333333333333333333333333"
	webImage = "mcr.microsoft.com/devcontainers/javascript-node:24@sha256:4444444444444444444444444444444444444444444444444444444444444444"
)

// exampleStudio is the fixture model: Example Studio, with one Go API leaf and one web leaf that consumes it, built
// the way Odin builds one, from packs' services and settings.
func exampleStudio() Model {
	postgres := NewService("postgres", schema.PackService{
		Image: pgImage,
		Env:   map[string]string{"POSTGRES_HOST_AUTH_METHOD": "trust", "POSTGRES_DB": "app"},
		Ports: []int{5432},
		Local: &schema.PackLocal{
			Volumes:     []schema.PackVolume{{Name: "postgres-data", Path: "/var/lib/postgresql"}},
			Healthcheck: &schema.PackHealthcheck{Test: []string{"CMD", "pg_isready", "-U", "postgres"}, Interval: "2s", Timeout: "5s", Retries: 30},
		},
	})
	s3 := NewService("s3", schema.PackService{
		Image:   s3Image,
		Ports:   []int{8333, 9333},
		Command: []string{"server", "-s3"},
		Local: &schema.PackLocal{
			Volumes:    []schema.PackVolume{{Name: "s3-data", Path: "/data"}},
			Entrypoint: []string{"/bin/sh", "-c"},
			Command:    []string{"echo \"$S3_ACCESS_KEY_ID\" > /data/id && exec weed server -s3 -dir=/data"},
			Secrets:    []string{"S3_SECRET_ACCESS_KEY", "S3_ACCESS_KEY_ID"},
			Env:        map[string]string{"S3_ACCESS_KEY_ID": "${S3_ACCESS_KEY_ID}", "S3_SECRET_ACCESS_KEY": "${S3_SECRET_ACCESS_KEY}"},
		},
	})
	dbURL := schema.PackSetting{Need: "postgres", Format: "postgres://postgres@{host}:{port}/app?sslmode=disable"}
	s3URL := schema.PackSetting{Need: "s3", Format: "http://{host}:{port}"}
	apiURL := schema.PackSetting{Consumes: "api", Format: "http://{host}:{port}"}
	secret := schema.PackSetting{Secret: true}
	return Model{
		Project:        "Example Studio",
		ComposeVersion: "2.40.3",
		Services:       []Service{postgres, s3},
		Leaves: []Leaf{
			{
				Dir: "repos/api", Service: "api", Realm: "helheim-go", Port: 8080, Image: goImage,
				Lint: `test -z "$(gofmt -l .)" && go vet ./...`, Test: "go test ./...",
				Needs: []string{"postgres", "s3"},
				Settings: []Setting{
					NewSetting("DATABASE_URL", dbURL, "postgres", 5432),
					NewSetting("PORT", schema.PackSetting{Value: "8080"}, "", 0),
					NewSetting("S3_ACCESS_KEY_ID", secret, "", 0),
					NewSetting("S3_BUCKET", schema.PackSetting{Value: "photos"}, "", 0),
					NewSetting("S3_ENDPOINT", s3URL, "s3", 8333),
					NewSetting("S3_SECRET_ACCESS_KEY", secret, "", 0),
				},
			},
			{
				Dir: "repos/web", Service: "web", Realm: "midgard-react", Port: 3000, HostPort: 3000, Image: webImage,
				Lint: "npm run lint", Test: "npm test",
				Needs:    []string{"s3"},
				Consumes: []LeafRef{{Dir: "repos/api", Service: "api"}},
				Settings: []Setting{
					NewSetting("API_URL", apiURL, "api", 8080),
					NewSetting("HOST", schema.PackSetting{Value: "0.0.0.0"}, "", 0),
					NewSetting("PORT", schema.PackSetting{Value: "3000"}, "", 0),
				},
			},
		},
		Secrets: []string{"S3_ACCESS_KEY_ID", "S3_SECRET_ACCESS_KEY"},
	}
}

func TestNewServiceResolvesTheLocalBlock(t *testing.T) {
	m := exampleStudio()
	s3 := m.Services[1]
	if s3.Name != "s3" || s3.Image != s3Image {
		t.Fatalf("s3 = %+v", s3)
	}
	if !slices.Equal(s3.Command, []string{"echo \"$S3_ACCESS_KEY_ID\" > /data/id && exec weed server -s3 -dir=/data"}) {
		t.Errorf("Command = %q, want the local command over the sandbox's", s3.Command)
	}
	if !slices.Equal(s3.Secrets, []string{"S3_ACCESS_KEY_ID", "S3_SECRET_ACCESS_KEY"}) {
		t.Errorf("Secrets = %q, want sorted", s3.Secrets)
	}
	pg := m.Services[0]
	if want := []Var{{"POSTGRES_DB", "app"}, {"POSTGRES_HOST_AUTH_METHOD", "trust"}}; !slices.Equal(pg.Env, want) {
		t.Errorf("Env = %v, want %v", pg.Env, want)
	}
	// With no local block, the service keeps the sandbox's command and gets no volume or healthcheck.
	bare := NewService("cache", schema.PackService{Image: pgImage, Command: []string{"serve"}, Ports: []int{2, 1},
		Env: map[string]string{"A": "base", "B": "base"}})
	if !slices.Equal(bare.Command, []string{"serve"}) || bare.Healthcheck != nil || bare.Volumes != nil || !slices.Equal(bare.Ports, []int{1, 2}) {
		t.Errorf("bare = %+v", bare)
	}
	// The local env adds to the service's env and wins over it.
	over := NewService("x", schema.PackService{Image: pgImage, Env: map[string]string{"A": "base", "B": "base"},
		Local: &schema.PackLocal{Env: map[string]string{"B": "local", "C": "local"}}})
	if want := []Var{{"A", "base"}, {"B", "local"}, {"C", "local"}}; !slices.Equal(over.Env, want) {
		t.Errorf("Env = %v, want %v", over.Env, want)
	}
}

func TestNewSettingExpandsEachForm(t *testing.T) {
	m := exampleStudio()
	got := map[string]Setting{}
	for _, l := range m.Leaves {
		for _, s := range l.Settings {
			got[l.Service+"."+s.Name] = s
		}
	}
	for key, want := range map[string]Setting{
		"api.DATABASE_URL":     {Name: "DATABASE_URL", Value: "postgres://postgres@postgres:5432/app?sslmode=disable"},
		"api.PORT":             {Name: "PORT", Value: "8080"},
		"api.S3_ACCESS_KEY_ID": {Name: "S3_ACCESS_KEY_ID", Secret: true},
		"web.API_URL":          {Name: "API_URL", Value: "http://api:8080"},
	} {
		if got[key] != want {
			t.Errorf("%s = %+v, want %+v", key, got[key], want)
		}
	}
}

func TestTheFixtureIsAValidModel(t *testing.T) {
	if err := exampleStudio().Check(); err != nil {
		t.Fatal(err)
	}
}

func TestRenderMatchesTheGoldenFiles(t *testing.T) {
	files, err := Render(os.DirFS(filepath.Join("testdata", "templates")), exampleStudio())
	if err != nil {
		t.Fatal(err)
	}
	golden := filepath.Join("testdata", "golden")
	if *update {
		for p, b := range files {
			f := filepath.Join(golden, filepath.FromSlash(p))
			if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(f, b, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	want := map[string][]byte{}
	err = fs.WalkDir(os.DirFS(golden), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(filepath.Join(golden, filepath.FromSlash(p)))
		want[p] = b
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, wantPaths := sortedPaths(files), sortedPaths(want); !slices.Equal(got, wantPaths) {
		t.Fatalf("rendered %q, golden %q", got, wantPaths)
	}
	for p, b := range files {
		if !bytes.Equal(b, want[p]) {
			t.Errorf("%s differs from its golden file (go test ./starter -update rewrites them):\n%s", p, b)
		}
	}
}

func sortedPaths(files map[string][]byte) []string {
	var ps []string
	for p := range files {
		ps = append(ps, p)
	}
	slices.Sort(ps)
	return ps
}

func TestTwoRendersAreByteIdentical(t *testing.T) {
	templates := os.DirFS(filepath.Join("testdata", "templates"))
	a, err := Render(templates, exampleStudio())
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		b, err := Render(templates, exampleStudio())
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(sortedPaths(a), sortedPaths(b)) {
			t.Fatalf("paths %q, then %q", sortedPaths(a), sortedPaths(b))
		}
		for p := range a {
			if !bytes.Equal(a[p], b[p]) {
				t.Fatalf("%s differs between two renders", p)
			}
		}
	}
}

// renderOne renders a single template file, named name, with the fixture model.
func renderOne(name, text string, m Model) (map[string][]byte, error) {
	return Render(fstest.MapFS{name: {Data: []byte(text)}}, m)
}

func TestRenderRefusesAFieldTheModelLacks(t *testing.T) {
	for name, text := range map[string]string{
		"on the model":        "{{.Name}}",
		"on a leaf":           "{{range .Leaves}}{{.Port}}{{.Ports}}{{end}}",
		"through a nil block": "{{range .Services}}{{.Healthcheck.Test}}{{end}}",
	} {
		t.Run(name, func(t *testing.T) {
			m := exampleStudio()
			m.Services = append(m.Services, NewService("tmp", schema.PackService{Image: pgImage}))
			_, err := renderOne("x.tmpl", text, m)
			if err == nil || !strings.Contains(err.Error(), "x.tmpl") {
				t.Fatalf("Render() = %v, want an error naming x.tmpl", err)
			}
		})
	}
}

// What json writes reads back as the same values through a YAML parser, quotes, $ and all.
func TestJSONIsValidYAML(t *testing.T) {
	m := exampleStudio()
	m.Project = `Example "Studio" <b> & $HOME: 'x'`
	files, err := renderOne("x.yaml.tmpl", "name: {{json .Project}}\ncommand: {{json (index .Services 1).Command}}\nports: {{json (index .Services 1).Ports}}\n", m)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Name    string   `yaml:"name"`
		Command []string `yaml:"command"`
		Ports   []int    `yaml:"ports"`
	}
	if err := yaml.Unmarshal(files["x.yaml"], &got); err != nil {
		t.Fatalf("%s: %v", files["x.yaml"], err)
	}
	if got.Name != m.Project || !slices.Equal(got.Command, m.Services[1].Command) || !slices.Equal(got.Ports, []int{8333, 9333}) {
		t.Errorf("read back %+v from %s", got, files["x.yaml"])
	}
}

func TestJSONRefusesAStruct(t *testing.T) {
	_, err := renderOne("x.tmpl", "{{json (index .Leaves 0)}}", exampleStudio())
	if err == nil || !strings.Contains(err.Error(), "starter.Leaf") {
		t.Fatalf("Render() = %v, want the struct refused", err)
	}
}

func TestRenderRefusesAFunctionOutsideItsOwn(t *testing.T) {
	_, err := renderOne("x.tmpl", `{{env "HOME"}}`, exampleStudio())
	if err == nil || !strings.Contains(err.Error(), `"env" not defined`) {
		t.Fatalf("Render() = %v, want the function refused", err)
	}
}

func TestRenderRefusesALeafWithTwoSettingsOfOneName(t *testing.T) {
	m := exampleStudio()
	m.Leaves[1].Settings = append(m.Leaves[1].Settings, Setting{Name: "PORT", Value: "4000"})
	_, err := renderOne("x.tmpl", "{{.Project}}", m)
	if err == nil || !strings.Contains(err.Error(), "repos/web names the setting PORT twice") {
		t.Fatalf("Render() = %v, want the setting refused", err)
	}
}

// escapeFS lists one more file at its root than its MapFS holds, under a name that leaves the root.
type escapeFS struct {
	fstest.MapFS
	name string
}

func (f escapeFS) ReadDir(name string) ([]fs.DirEntry, error) {
	es, err := f.MapFS.ReadDir(name)
	if name == "." {
		es = append(es, fs.FileInfoToDirEntry(fileInfo(f.name)))
	}
	return es, err
}

func (f escapeFS) ReadFile(name string) ([]byte, error) {
	if name == f.name {
		return []byte("escaped"), nil
	}
	return f.MapFS.ReadFile(name)
}

type fileInfo string

func (i fileInfo) Name() string       { return string(i) }
func (i fileInfo) Size() int64        { return 0 }
func (i fileInfo) Mode() fs.FileMode  { return 0o644 }
func (i fileInfo) ModTime() time.Time { return time.Time{} }
func (i fileInfo) IsDir() bool        { return false }
func (i fileInfo) Sys() any           { return nil }

func TestRenderRefusesAPathOutsideTheUmbrella(t *testing.T) {
	for _, name := range []string{"../escape.tmpl", `..\escape.tmpl`} {
		t.Run(name, func(t *testing.T) {
			fsys := escapeFS{MapFS: fstest.MapFS{"ok.tmpl": {Data: []byte("ok")}}, name: name}
			_, err := Render(fsys, exampleStudio())
			if err == nil || !strings.Contains(err.Error(), "outside the umbrella") {
				t.Fatalf("Render() = %v, want the path refused", err)
			}
		})
	}
}

func TestRenderRefusesATemplateWithNoTarget(t *testing.T) {
	_, err := renderOne(".tmpl", "x", exampleStudio())
	if err == nil || !strings.Contains(err.Error(), "names no file") {
		t.Fatalf("Render() = %v, want the empty target refused", err)
	}
}

func TestRenderRefusesAFileThatIsNoTemplate(t *testing.T) {
	_, err := renderOne("Containerfile", "FROM scratch\n", exampleStudio())
	if err == nil || !strings.Contains(err.Error(), "Containerfile is not a template") {
		t.Fatalf("Render() = %v, want the plain file refused", err)
	}
}

func TestRenderRefusesASymlink(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "real.tmpl"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real.tmpl", filepath.Join(dir, "link.tmpl")); err != nil {
		t.Fatal(err)
	}
	_, err := Render(os.DirFS(dir), exampleStudio())
	if err == nil || !strings.Contains(err.Error(), "link.tmpl is not a regular file") {
		t.Fatalf("Render() = %v, want the symlink refused", err)
	}
}

func TestRenderRefusesATemplateThatDoesNotParse(t *testing.T) {
	_, err := renderOne("a/b.tmpl", "{{range .Leaves}}", exampleStudio())
	if err == nil || !strings.Contains(err.Error(), "a/b.tmpl") {
		t.Fatalf("Render() = %v, want the parse error", err)
	}
}

func TestRenderNamesFilesByTheirPathInTheUmbrella(t *testing.T) {
	files, err := Render(fstest.MapFS{
		"compose.yaml.tmpl":                    {Data: []byte("{{.Project}}")},
		".devcontainer/devcontainer.json.tmpl": {Data: []byte(`{{json .Project}}`)},
	}, exampleStudio())
	if err != nil {
		t.Fatal(err)
	}
	if got := sortedPaths(files); !slices.Equal(got, []string{".devcontainer/devcontainer.json", "compose.yaml"}) {
		t.Fatalf("paths = %q", got)
	}
	if string(files[".devcontainer/devcontainer.json"]) != `"Example Studio"` {
		t.Errorf("devcontainer.json = %q", files[".devcontainer/devcontainer.json"])
	}
}

func TestTheHelpers(t *testing.T) {
	for text, want := range map[string]string{
		`{{json "a <b> & \"c\""}}`:            `"a <b> & \"c\""`,
		`{{json (index .Leaves 0).Needs}}`:    `["postgres", "s3"]`,
		`{{json (index .Services 1).Ports}}`:  `[8333, 9333]`,
		`{{json (index .Leaves 1).HostPort}}`: `3000`,
		`{{json true}}`:                       `true`,
		`{{shell "it's $HOME"}}`:              `'it'\''s $HOME'`,
		`{{makeEscape "$(x) $$"}}`:            `$$(x) $$$$`,
		`{{upper "web"}}`:                     `WEB`,
	} {
		files, err := renderOne("x.tmpl", text, exampleStudio())
		if err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		if got := string(files["x"]); got != want {
			t.Errorf("%s = %s, want %s", text, got, want)
		}
	}
}

func TestCheckRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		edit func(*Model)
		want string
	}{
		"no project":                     {func(m *Model) { m.Project = "" }, "project"},
		"a project of two lines":         {func(m *Model) { m.Project = "a\nb" }, "project"},
		"a bad compose version":          {func(m *Model) { m.ComposeVersion = "1.29.2" }, "compose version"},
		"services out of order":          {func(m *Model) { slices.Reverse(m.Services) }, "services are not in order"},
		"a service twice":                {func(m *Model) { m.Services[1].Name = "postgres" }, `service "postgres" twice`},
		"a service with no image":        {func(m *Model) { m.Services[0].Image = "" }, "postgres has no image"},
		"a bad service name":             {func(m *Model) { m.Services[0].Name = "Post gres" }, "service name"},
		"env out of order":               {func(m *Model) { slices.Reverse(m.Services[0].Env) }, "env is not in order"},
		"a volume of two services":       {func(m *Model) { m.Services[1].Volumes[0].Name = "postgres-data" }, `volume "postgres-data" twice`},
		"a volume at a relative path":    {func(m *Model) { m.Services[1].Volumes[0].Path = "data" }, "absolute"},
		"an undeclared service secret":   {func(m *Model) { m.Secrets = m.Secrets[:1] }, "S3_SECRET_ACCESS_KEY"},
		"secrets out of order":           {func(m *Model) { slices.Reverse(m.Secrets) }, "secrets are not in order"},
		"a bad secret name":              {func(m *Model) { m.Secrets = append(m.Secrets, "lower") }, `secret name "lower"`},
		"leaves out of order":            {func(m *Model) { slices.Reverse(m.Leaves) }, "leaves are not in order"},
		"a leaf outside the umbrella":    {func(m *Model) { m.Leaves[0].Dir = "../api" }, "outside the umbrella"},
		"a leaf at the root":             {func(m *Model) { m.Leaves[0].Dir = "." }, "outside the umbrella"},
		"a leaf at an absolute path":     {func(m *Model) { m.Leaves[0].Dir = "/repos/api" }, "outside the umbrella"},
		"a leaf named as a service":      {func(m *Model) { m.Leaves[0].Service = "postgres" }, `service "postgres" twice`},
		"two leaves of one service":      {func(m *Model) { m.Leaves[1].Service = "api" }, `service "api" twice`},
		"a leaf of no realm":             {func(m *Model) { m.Leaves[0].Realm = "" }, "realm"},
		"a leaf of no dev image":         {func(m *Model) { m.Leaves[0].Image = "" }, "repos/api has no dev container image"},
		"a leaf of no lint":              {func(m *Model) { m.Leaves[0].Lint = "" }, "make lint"},
		"a leaf of no test":              {func(m *Model) { m.Leaves[0].Test = "" }, "make test"},
		"a published leaf of no port":    {func(m *Model) { m.Leaves[1].Port = 0 }, "listens on no port"},
		"a host port out of range":       {func(m *Model) { m.Leaves[1].HostPort = 70000 }, "host port"},
		"two leaves on one host port":    {func(m *Model) { m.Leaves[0].HostPort = 3000 }, "host port 3000 twice"},
		"a need that is no service":      {func(m *Model) { m.Leaves[1].Needs = []string{"redis"} }, `needs "redis"`},
		"needs out of order":             {func(m *Model) { slices.Reverse(m.Leaves[0].Needs) }, "needs are not in order"},
		"settings out of order":          {func(m *Model) { slices.Reverse(m.Leaves[0].Settings) }, "settings are not in order"},
		"a bad setting name":             {func(m *Model) { m.Leaves[0].Settings[0].Name = "db" }, `setting name "db"`},
		"a secret setting with a value":  {func(m *Model) { m.Leaves[0].Settings[2].Value = "x" }, "S3_ACCESS_KEY_ID is a secret and has a value"},
		"an undeclared secret setting":   {func(m *Model) { m.Leaves[0].Settings[2].Name = "S3_AKEY" }, "S3_AKEY"},
		"a consumed leaf that is absent": {func(m *Model) { m.Leaves[1].Consumes[0].Dir = "repos/gone" }, "repos/gone"},
		"a consumed leaf's other name":   {func(m *Model) { m.Leaves[1].Consumes[0].Service = "backend" }, "backend"},
		"a leaf consuming itself":        {func(m *Model) { m.Leaves[0].Consumes = []LeafRef{{Dir: "repos/api", Service: "api"}} }, "itself"},
		// A field a template prints raw takes only safe characters.
		"a leaf folder with a make call":    {func(m *Model) { m.Leaves[0].Dir = "repos/a$(shell x)" }, `leaf folder "repos/a$(shell x)"`},
		"a leaf folder with a space":        {func(m *Model) { m.Leaves[0].Dir = "repos/a pi" }, `leaf folder "repos/a pi"`},
		"a leaf folder with a dot segment":  {func(m *Model) { m.Leaves[0].Dir = "repos/./api" }, `leaf folder "repos/./api"`},
		"a leaf image with a space":         {func(m *Model) { m.Leaves[0].Image = goImage + " rm" }, "leaf repos/api: the dev image"},
		"a leaf image of an option":         {func(m *Model) { m.Leaves[0].Image = "--privileged" }, "leaf repos/api: the dev image"},
		"a leaf image of a volume option":   {func(m *Model) { m.Leaves[0].Image = "-v/:/h" }, "leaf repos/api: the dev image"},
		"a leaf image with no digest":       {func(m *Model) { m.Leaves[0].Image = "mcr.microsoft.com/devcontainers/go:1.26" }, "leaf repos/api: the dev image"},
		"a leaf image starting with a dash": {func(m *Model) { m.Leaves[0].Image = "-" + goImage }, "leaf repos/api: the dev image"},
		"a leaf image with a quote":         {func(m *Model) { m.Leaves[0].Image = `go"` }, "leaf repos/api: the dev image"},
		"a leaf realm with a newline":       {func(m *Model) { m.Leaves[0].Realm = "helheim\ngo" }, "leaf repos/api: the realm"},
		"a leaf realm in upper case":        {func(m *Model) { m.Leaves[0].Realm = "Helheim" }, "leaf repos/api: the realm"},
		"a service image with a newline":    {func(m *Model) { m.Services[0].Image = pgImage + "\nx: y" }, "service postgres: the image"},
		"a service image with a make call":  {func(m *Model) { m.Services[0].Image = "pg$(x)" }, "service postgres: the image"},
		"a healthcheck interval of words":   {func(m *Model) { m.Services[0].Healthcheck.Interval = "2s; rm" }, "service postgres: the healthcheck interval"},
		"a healthcheck timeout with quote":  {func(m *Model) { m.Services[0].Healthcheck.Timeout = `5s"` }, "service postgres: the healthcheck timeout"},
		"a volume path with a space":        {func(m *Model) { m.Services[0].Volumes[0].Path = "/var/lib/post gres" }, "service postgres: volume postgres-data"},
		"a volume path with a colon":        {func(m *Model) { m.Services[0].Volumes[0].Path = "/data:/etc" }, "service postgres: volume postgres-data"},
		"a volume path with dot dot":        {func(m *Model) { m.Services[0].Volumes[0].Path = "/data/../etc" }, "service postgres: volume postgres-data"},
		"an env name with a colon":          {func(m *Model) { m.Services[0].Env[0].Name = "A: b" }, `service postgres: the env name "A: b"`},
		"an env name with a newline":        {func(m *Model) { m.Services[0].Env[0].Name = "A\nB" }, `service postgres: the env name "A\nB"`},
	} {
		t.Run(name, func(t *testing.T) {
			m := exampleStudio()
			c.edit(&m)
			err := m.Check()
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Check() = %v, want an error containing %q", err, c.want)
			}
			// Render refuses the same model before it reads a template.
			if _, err := Render(fstest.MapFS{}, m); err == nil {
				t.Fatal("Render() accepted a model Check refuses")
			}
		})
	}
}
