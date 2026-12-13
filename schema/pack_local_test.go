package schema

import (
	"reflect"
	"strings"
	"testing"
)

const localImage = "docker.io/chrislusf/seaweedfs:4.45@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

func localService(extra string) string {
	return "services:\n  s3:\n    image: " + localImage + "\n    ports: [8333]\n    command: [\"server\"]\n" + extra
}

const localBlock = `    local:
      volumes:
        - {name: s3-data, path: /data}
      healthcheck:
        test: ["CMD", "wget", "-q", "http://localhost:8333"]
        interval: 5s
        timeout: 3s
        retries: 10
      entrypoint: ["/bin/sh", "-c"]
      command: ["echo $$KEY > /etc/id && exec weed server"]
      secrets: [S3_ACCESS_KEY_ID, S3_SECRET_ACCESS_KEY]
      env:
        AWS_ACCESS_KEY_ID: ${S3_ACCESS_KEY_ID}
        AWS_SECRET_ACCESS_KEY: ${S3_SECRET_ACCESS_KEY}
`

func TestPackServiceLocal(t *testing.T) {
	with, err := LoadPack(writePack(t, localService(localBlock)))
	if err != nil {
		t.Fatalf("a pack with a local block: %v", err)
	}
	without, err := LoadPack(writePack(t, localService("")))
	if err != nil {
		t.Fatal(err)
	}
	l := with.Services["s3"].Local
	if l == nil || len(l.Volumes) != 1 || l.Volumes[0].Name != "s3-data" || l.Volumes[0].Path != "/data" ||
		l.Healthcheck == nil || l.Healthcheck.Retries != 10 || l.Healthcheck.Interval != "5s" || l.Healthcheck.Timeout != "3s" ||
		len(l.Healthcheck.Test) != 4 || len(l.Entrypoint) != 2 || len(l.Command) != 1 ||
		len(l.Secrets) != 2 || l.Env["AWS_ACCESS_KEY_ID"] != "${S3_ACCESS_KEY_ID}" {
		t.Errorf("Local = %+v", l)
	}
	if without.Services["s3"].Local != nil {
		t.Error("a service without a block has a Local")
	}
	if !reflect.DeepEqual(with.ServiceList(), without.ServiceList()) {
		t.Errorf("ServiceList differs: %+v vs %+v", with.ServiceList(), without.ServiceList())
	}
}

func TestPackServiceDollarRule(t *testing.T) {
	if _, err := LoadPack(writePack(t, strings.Replace(localService(""), `["server"]`, `["server $X"]`, 1))); err == nil || !strings.Contains(err.Error(), "command argument 1 has a '$'") {
		t.Errorf("a $ in command: %v, want refusal", err)
	}
	if _, err := LoadPack(writePack(t, localService("    env:\n      A: $B\n"))); err == nil {
		t.Error("a $ in env: want refusal")
	}
	if _, err := LoadPack(writePack(t, localService(localBlock))); err != nil {
		t.Errorf("a $ in local.command: %v", err)
	}
}

func TestPackServiceLocalRefused(t *testing.T) {
	for name, c := range map[string]struct{ block, want string }{
		"an unknown key":        {"    local:\n      ports: [1]\n", "additional properties 'ports'"},
		"a volume without path": {"    local:\n      volumes: [{name: a}]\n", "missing property 'path'"},
		"a relative mount":      {"    local:\n      volumes: [{name: a, path: data}]\n", "/local/volumes/0/path"},
		"a healthcheck no test": {"    local:\n      healthcheck: {retries: 3}\n", "missing property 'test'"},
		"zero retries":          {"    local:\n      healthcheck: {test: [CMD, \"true\"], retries: 0}\n", "/healthcheck/retries"},
		"a lower case secret":   {"    local:\n      secrets: [key]\n", "/local/secrets/0"},
		"a secret named twice":  {"    local:\n      secrets: [KEY, KEY]\n", `local.secrets names "KEY" twice`},
		"an env of an unknown":  {"    local:\n      env: {A: \"${NOPE}\"}\n", "${NOPE}"},
		"an empty command":      {"    local:\n      command: []\n", "/local/command"},
		"a volume named twice":  {"    local:\n      volumes: [{name: a, path: /a}, {name: a, path: /b}]\n", `local.volumes names "a" twice`},
	} {
		if _, err := LoadPack(writePack(t, localService(c.block))); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: LoadPack() = %v, want an error containing %q", name, err, c.want)
		}
	}
}

func TestPackComposeVersion(t *testing.T) {
	p, err := LoadPack(writePack(t, localService("")+"compose_version: 2.40.3\n"))
	if err != nil || p.ComposeVersion != "2.40.3" {
		t.Fatalf("LoadPack() = %+v, %v", p, err)
	}
	for name, v := range map[string]string{"v1": "1.29.2", "a short one": "2.40", "a word": "latest", "a prefix": "v2.40.3"} {
		if _, err := LoadPack(writePack(t, localService("")+"compose_version: "+v+"\n")); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	build := "sandbox:\n  stack: " + digest + "\ncompose_version: 2.40.3\n"
	if _, err := LoadPack(writePack(t, build)); err == nil || !strings.Contains(err.Error(), "compose_version") {
		t.Errorf("a build realm's compose_version: %v, want refusal", err)
	}
}
