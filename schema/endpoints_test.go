package schema

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// parseEndpoints parses a config with scripted roles, both caps in dollars and the endpoints given.
func parseEndpoints(endpoints string) (*Factory, error) {
	return ParseFactory("factory.yaml", []byte(scriptedRoles+paidCaps+"endpoints:\n"+endpoints), ad)
}

// refusedEndpoints fails unless the endpoints are refused with every text of want, and returns the message.
func refusedEndpoints(t *testing.T, endpoints string, want ...string) string {
	t.Helper()
	_, err := parseEndpoints(endpoints)
	if err == nil {
		t.Fatalf("%s: ParseFactory() = nil, want a refusal with %q", endpoints, want)
	}
	for _, w := range append(want, "factory.yaml") {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("%s: ParseFactory() = %v, want %q in it", endpoints, err, w)
		}
	}
	return err.Error()
}

func TestAnEndpoint(t *testing.T) {
	t.Run("every field", func(t *testing.T) {
		f, err := parseEndpoints(`  claude:
    credential: {command: [op, read, x]}
  openrouter:
    credential: {env: MY_KEY}
    inactivity: 10m
  home:
    url: http://127.0.0.1:8088/v1
    api: openai
    paid: false
    private: true
    inactivity: 30s
    credential: {env: HOME_KEY}
`)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]Endpoint{
			"claude":     {URL: "https://api.anthropic.com", API: APIAnthropic, Credential: &CredentialSource{Command: []string{"op", "read", "x"}}},
			"openrouter": {URL: "https://openrouter.ai/api/v1", API: APIOpenAI, Paid: true, Credential: &CredentialSource{Env: "MY_KEY"}, Inactivity: "10m"},
			"home":       {URL: "http://127.0.0.1:8088/v1", API: APIOpenAI, Private: true, Credential: &CredentialSource{Env: "HOME_KEY"}, Inactivity: "30s"},
		}
		if !reflect.DeepEqual(f.Endpoints, want) {
			t.Errorf("Endpoints = %+v, want %+v", f.Endpoints, want)
		}
	})
	t.Run("the defaults", func(t *testing.T) {
		f, err := parseEndpoints("  claude: {}\n  openrouter: {}\n  far: {url: https://models.example}\n")
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]Endpoint{
			"claude":     {URL: "https://api.anthropic.com", API: APIAnthropic},
			"openrouter": {URL: "https://openrouter.ai/api/v1", API: APIOpenAI, Paid: true},
			"far":        {URL: "https://models.example", API: APIOpenAI, Paid: true},
		}
		if !reflect.DeepEqual(f.Endpoints, want) {
			t.Errorf("Endpoints = %+v, want %+v", f.Endpoints, want)
		}
	})
	t.Run("no block", func(t *testing.T) {
		if f, err := ParseFactory("factory.yaml", []byte(scriptedRoles+fullCaps), ad); err != nil || f.Endpoints != nil {
			t.Errorf("Endpoints = %+v, %v, want none", f, err)
		}
	})
	t.Run("a merge key", func(t *testing.T) {
		f, err := parseEndpoints("  a: &a {url: https://a.example, paid: false}\n  b: {<<: *a, url: https://b.example}\n  c: {<<: *a, paid: true}\n")
		if err != nil {
			t.Fatal(err)
		}
		if b, c := f.Endpoints["b"], f.Endpoints["c"]; b.Paid || b.URL != "https://b.example" || !c.Paid || c.URL != "https://a.example" {
			t.Errorf("b = %+v, c = %+v", b, c)
		}
	})
	for name, c := range map[string]struct{ entry, want string }{
		"an unknown key":            {"home: {url: https://h.example, gpu: 1}", "endpoints.home.gpu"},
		"no url":                    {"home: {paid: false}", "endpoints.home.url"},
		"nothing at all":            {"home:", "endpoints.home"},
		"a list":                    {"home: [a]", "endpoints.home"},
		"a url that is no text":     {"home: {url: 5}", "endpoints.home.url"},
		"an unknown protocol":       {"home: {url: https://h.example, api: grpc}", "endpoints.home.api"},
		"the protocol of Claude":    {"home: {url: https://h.example, api: anthropic}", "endpoints.home.api"},
		"paid as a word":            {"home: {url: https://h.example, paid: \"no\"}", "endpoints.home.paid"},
		"private as a number":       {"home: {url: https://h.example, private: 1}", "endpoints.home.private"},
		"inactivity too short":      {"home: {url: https://h.example, inactivity: 29s}", "endpoints.home.inactivity"},
		"inactivity too long":       {"home: {url: https://h.example, inactivity: 61m}", "endpoints.home.inactivity"},
		"inactivity below zero":     {"home: {url: https://h.example, inactivity: -5m}", "endpoints.home.inactivity"},
		"inactivity on a known one": {"claude: {inactivity: soon}", "endpoints.claude.inactivity"},
		"inactivity empty":          {"home: {url: https://h.example, inactivity: \"\"}", "endpoints.home.inactivity"},
		"a name in capitals":        {"Home: {url: https://h.example}", `endpoints: "Home" is not`},
		"a known name in capitals":  {"OpenRouter: {url: https://h.example}", `endpoints: "OpenRouter" is not`},
		"a name with a slash":       {"a/b: {url: https://h.example}", `endpoints: "a/b" is not`},
		"a name with a comma":       {"\"a,b\": {url: https://h.example}", `endpoints: "a,b" is not`},
		"a name with a dot":         {"run.yaml: {url: https://h.example}", `endpoints: "run.yaml" is not`},
		"a name that ends in -":     {"a-: {url: https://h.example}", `endpoints: "a-" is not`},
		"an empty name":             {"\"\": {url: https://h.example}", `endpoints: "" is not`},
		"a name of 33 characters":   {strings.Repeat("a", 33) + ": {url: https://h.example}", "is not an endpoint's name"},
	} {
		t.Run(name, func(t *testing.T) { refusedEndpoints(t, "  "+c.entry+"\n", c.want) })
	}
}

func TestTheAddressOfAnEndpoint(t *testing.T) {
	t.Run("one address has one form", func(t *testing.T) {
		for raw, want := range map[string]string{
			"https://models.example/v1":           "https://models.example/v1",
			"https://models.example/v1/":          "https://models.example/v1",
			"https://models.example/":             "https://models.example",
			"HTTPS://Models.Example:443/V1":       "https://models.example/V1",
			"https://models.example:0443":         "https://models.example",
			"http://models.example:80":            "http://models.example",
			"http://models.example:443":           "http://models.example:443",
			"https://models.example:8443/a/b.c-d": "https://models.example:8443/a/b.c-d",
			"http://LocalHost:8088/v1":            "http://localhost:8088/v1",
			"http://192.0.2.7:8088":               "http://192.0.2.7:8088",
			"http://[2001:DB8:0::7]:8088/v1":      "http://[2001:db8::7]:8088/v1",
			"http://my_box:8088":                  "http://my_box:8088",
		} {
			f, err := parseEndpoints("  home: {url: \"" + raw + "\"}\n")
			if err != nil {
				t.Errorf("%s: %v", raw, err)
				continue
			}
			if got := f.Endpoints["home"].URL; got != want {
				t.Errorf("%s: URL = %q, want %q", raw, got, want)
			}
		}
	})
	// planted stands in each address that is refused, and in no message.
	const planted = "pl4nted"
	for name, raw := range map[string]string{
		"empty":                          "",
		"no scheme":                      "models.example/pl4nted",
		"no scheme, with a port":         "models.example:8088/pl4nted",
		"another scheme":                 "ftp://models.example/pl4nted",
		"a socket":                       "unix:///run/pl4nted",
		"no slashes":                     "https:models.example/pl4nted",
		"no host":                        "https:///pl4nted",
		"only a port":                    "https://:8088/pl4nted",
		"a user":                         "https://pl4nted@models.example",
		"a user and a password":          "https://me:pl4nted@models.example",
		"a password with a slash":        "https://me:pl4/pl4nted@models.example",
		"an empty user":                  "https://@models.example/pl4nted",
		"a query":                        "https://models.example/v1?key=pl4nted",
		"an empty query":                 "https://models.example/pl4nted?",
		"a fragment":                     "https://models.example/v1#pl4nted",
		"an empty fragment":              "https://models.example/pl4nted#",
		"an escape in the host":          "https://%70l4nted.example",
		"an escape in the path":          "https://models.example/pl4nted%2f..",
		"an escape of a plain letter":    "https://models.example/%70l4nted",
		"two dots in the path":           "https://models.example/v1/../pl4nted",
		"one dot in the path":            "https://models.example/./pl4nted",
		"two slashes in the path":        "https://models.example//pl4nted",
		"two slashes at the end":         "https://models.example/pl4nted//",
		"a space in the path":            "https://models.example/pl4nted x",
		"a space before":                 " https://models.example/pl4nted",
		"a backslash":                    `https://models.example\\pl4nted`,
		"a dot after the name":           "https://pl4nted.example.",
		"two dots in the name":           "https://pl4nted..example",
		"a name that starts with -":      "https://-pl4nted.example",
		"letters outside ASCII":          "https://pl4nted.ｅxample",
		"a label that is too long":       "https://pl4nted" + strings.Repeat("a", 60) + ".example",
		"a name that is too long":        "https://pl4nted" + strings.Repeat(".aaaaaaa", 40),
		"a port of zero":                 "https://pl4nted.example:0",
		"a port that is too high":        "https://pl4nted.example:65536",
		"a port that is huge":            "https://pl4nted.example:99999999999999999999",
		"a port below zero":              "https://pl4nted.example:-1",
		"a port that is a word":          "https://pl4nted.example:http",
		"a colon with no port":           "https://pl4nted.example:/v1",
		"a short IPv4 address":           "http://127.1/pl4nted",
		"an IPv4 address as one number":  "http://2130706433/pl4nted",
		"an IPv4 address in hexadecimal": "http://0x7f.0.0.0x1/pl4nted",
		"an IPv4 address with a zero":    "http://127.0.0.01/pl4nted",
		"an IPv6 address, no brackets":   "http://::1/pl4nted",
		"an IPv6 address with a zone":    "http://[fe80::1%25eth0]/pl4nted",
		"an open bracket":                "http://[::1/pl4nted",
	} {
		t.Run(name, func(t *testing.T) {
			if msg := refusedEndpoints(t, "  home: {url: \""+raw+"\"}\n", "endpoints.home.url"); strings.Contains(msg, planted) || strings.Contains(msg, "l4nted") {
				t.Errorf("the message shows a part of the address: %s", msg)
			}
		})
	}
}

// The known endpoints are data in one table, and no line of a config changes what the table says.
func TestAKnownEndpointCannotBeBent(t *testing.T) {
	t.Run("the table", func(t *testing.T) {
		for name, want := range map[string]Endpoint{
			EndpointClaude:     {URL: "https://api.anthropic.com", API: APIAnthropic},
			EndpointOpenRouter: {URL: "https://openrouter.ai/api/v1", API: APIOpenAI, Paid: true},
		} {
			if got, ok := KnownEndpoint(name); !ok || !reflect.DeepEqual(got, want) {
				t.Errorf("KnownEndpoint(%q) = %+v, %v, want %+v", name, got, ok, want)
			}
		}
		if e, ok := KnownEndpoint("home"); ok {
			t.Errorf("KnownEndpoint(home) = %+v, want none", e)
		}
	})
	for _, name := range []string{"claude", "openrouter"} {
		known, _ := KnownEndpoint(name)
		for key, value := range map[string]string{
			"url": known.URL, "api": known.API, "paid": "false", "private": "true",
		} {
			t.Run(name+" "+key, func(t *testing.T) {
				refusedEndpoints(t, "  "+name+": {"+key+": "+value+"}\n", "endpoints."+name+"."+key)
			})
		}
		t.Run(name+" by a merge key", func(t *testing.T) {
			refusedEndpoints(t, "  home: &h {url: https://h.example, paid: false}\n  "+name+": {<<: *h}\n", "endpoints."+name+".")
		})
	}
	for name, url := range map[string]string{
		"openrouter":                      "https://openrouter.ai/api/v1",
		"openrouter, another path":        "https://openrouter.ai/other",
		"openrouter, no path":             "https://openrouter.ai",
		"openrouter in capitals":          "HTTPS://OpenRouter.AI/api/v1",
		"openrouter with its port":        "https://openrouter.ai:443/api/v1",
		"openrouter with zeros before it": "https://openrouter.ai:0443/api/v1",
		"openrouter on another port":      "https://openrouter.ai:8443/api/v1",
		"openrouter over http":            "http://openrouter.ai/api/v1",
		"claude":                          "https://api.anthropic.com",
		"claude in capitals, with a port": "https://API.Anthropic.com:443/v1/",
	} {
		t.Run("an own endpoint at "+name, func(t *testing.T) {
			known, _, _ := strings.Cut(strings.ReplaceAll(name, ",", " "), " ")
			refusedEndpoints(t, "  mine: {url: \""+url+"\", paid: false}\n", "endpoints.mine.url", "the address of "+known)
		})
	}
	// Another host is another address, also one under the name of a known endpoint: paid and private are the operator's word there.
	for _, url := range []string{"https://eu.openrouter.ai/api/v1", "https://notopenrouter.ai/api/v1", "https://openrouter.ai.h.example"} {
		f, err := parseEndpoints("  mine: {url: \"" + url + "\", paid: false, private: true}\n")
		if err != nil {
			t.Errorf("%s: %v", url, err)
		} else if e := f.Endpoints["mine"]; e.URL != url || e.Paid || !e.Private {
			t.Errorf("%s: read as %+v", url, e)
		}
	}
	for name, url := range map[string]string{ // refused for their form, so they reach no known address either
		"a dot after the name":  "https://openrouter.ai./api/v1",
		"an escape in the name": "https://openrouter%2eai/api/v1",
		"wide letters":          "https://ｏpenrouter.ai/api/v1",
		"a wide dot":            "https://openrouter。ai/api/v1",
		"a user before it":      "https://h.example@openrouter.ai/api/v1",
	} {
		t.Run(name, func(t *testing.T) {
			refusedEndpoints(t, "  mine: {url: \""+url+"\", paid: false}\n", "endpoints.mine.url")
		})
	}
}

func TestTheCredentialOfAnEndpointIsGuarded(t *testing.T) {
	const planted = "pl4nted"
	for name, c := range map[string]struct{ entry, want string }{
		"neither command nor env":   {"claude: {credential: {}}", "endpoints.claude.credential"},
		"both":                      {"claude: {credential: {command: [pl4nted], env: MY_KEY}}", "endpoints.claude.credential"},
		"the credential itself":     {"claude: {credential: pl4nted}", "endpoints.claude.credential"},
		"the credential as a key":   {"claude: {credential: {pl4nted}}", "endpoints.claude.credential"},
		"a key beside command":      {"claude: {credential: {command: [op], pl4nted: x}}", "endpoints.claude.credential"},
		"a list":                    {"claude: {credential: [pl4nted]}", "endpoints.claude.credential"},
		"nothing":                   {"claude: {credential: }", "endpoints.claude.credential"},
		"command as text":           {"claude: {credential: {command: op read pl4nted}}", "endpoints.claude.credential.command"},
		"command empty":             {"claude: {credential: {command: []}}", "endpoints.claude.credential.command"},
		"an empty argument":         {"claude: {credential: {command: [pl4nted, \"\"]}}", "endpoints.claude.credential.command.1"},
		"an argument that is a map": {"claude: {credential: {command: [op, {pl4nted: x}]}}", "endpoints.claude.credential.command.1"},
		"the credential in env":     {"claude: {credential: {env: sk-pl4nted}}", "endpoints.claude.credential.env"},
		"env with a dollar":         {"claude: {credential: {env: $pl4nted}}", "endpoints.claude.credential.env"},
		"env empty":                 {"claude: {credential: {env: \"\"}}", "endpoints.claude.credential.env"},
		"env as a list":             {"claude: {credential: {env: [pl4nted]}}", "endpoints.claude.credential.env"},
		"a tag that does not fit":   {"claude: {credential: {env: !!int pl4nted}}", "!!int"},
		"a tag before two lines":    {"claude: {credential: {env: !!int \"a\\npl4nted\"}}", "!!int"},
		"an alias with no anchor":   {"claude: {credential: {env: *pl4nted}}", "unknown anchor"},
		"a key that stands twice":   {"claude: {credential: {pl4nted: a, pl4nted: b}}", "already defined at line"},
		"a key of the endpoint":     {"claude: {pl4nted: x}", "endpoints.claude: "},
		"a long key of it":          {"claude: {pl4nted" + strings.Repeat("a", 30) + ": x}", "endpoints.claude: "},
		"the endpoint's inactivity": {"claude: {inactivity: pl4nted}", "endpoints.claude.inactivity"},
		"an endpoint's name":        {"\"https://u:a/b pl4nted@h\": {}", "endpoints: "},
		"a model's name":            {"openrouter: {models: {\"https://u:a/b pl4nted@h\": {}}}", "endpoints.openrouter.models: "},
		"a credential over http": {"home: {url: http://h.example/v1, credential: {command: [op, pl4nted]}}",
			"endpoints.home.credential"},
		"over http, in a private network": {"home: {url: http://192.168.1.5:8088, credential: {env: K}}", "endpoints.home.credential"},
		"over http, another name of this machine": {"home: {url: \"http://[::1]:8088\", credential: {env: K}}",
			"endpoints.home.credential"},
		"over http, a name that only starts so": {"home: {url: http://localhost.h.example, credential: {env: K}}", "endpoints.home.credential"},
	} {
		t.Run(name, func(t *testing.T) {
			if msg := refusedEndpoints(t, "  "+c.entry+"\n", c.want); strings.Contains(msg, planted) {
				t.Errorf("the message shows what stands in the credential: %s", msg)
			}
		})
	}
	for url, here := range map[string]bool{
		"http://127.0.0.1:8088/v1": true, "http://localhost:8088": true, "http://LOCALHOST": true, "https://localhost": true,
		"https://h.example": false, "https://127.0.0.2": false, "https://[::1]": false, "https://0.0.0.0": false,
	} {
		f, err := parseEndpoints("  home: {url: \"" + url + "\", credential: {env: K}}\n")
		if err != nil {
			t.Errorf("%s with a credential: %v", url, err)
			continue
		}
		if got := f.Endpoints["home"].OnThisMachine(); got != here {
			t.Errorf("%s: OnThisMachine() = %v, want %v", url, got, here)
		}
	}
}

func TestAnEndpointCanNameACredentialCommand(t *testing.T) {
	for entry, want := range map[string]bool{
		"claude: {credential: {command: [op]}}": true, "claude: {credential: {env: K}}": false, "claude: {}": false,
	} {
		f, err := parseEndpoints("  " + entry + "\n")
		if err != nil {
			t.Fatal(err)
		}
		if got := f.NamesCredentialCommand(); got != want {
			t.Errorf("%s: NamesCredentialCommand() = %v, want %v", entry, got, want)
		}
	}
}

func TestTheFactsOfAModel(t *testing.T) {
	const home = "  home: {url: \"http://127.0.0.1:8088\", paid: false, models: "
	t.Run("every fact", func(t *testing.T) {
		f, err := parseEndpoints(`  openrouter:
    models:
      glm-5: {as: z-ai/glm-5, context: 200000, output: 32000, images: true, efforts: [low, high, off], price: {input: 0.6, output: 2.2, cache_read: 0.11, cache_write: 0.7}}
      plain: {context: 1, output: 1, price: {input: 0.2, output: 0.8}}
      free-cache: {context: 1, output: 1, price: {input: 0.2, output: 0.8, cache_read: 0}}
  home:
    url: http://127.0.0.1:8088/v1
    paid: false
    models:
      glm-5: {context: 262144, output: 32768}
      priced: {context: 8, output: 4, efforts: [], price: {input: 0, output: 0}}
`)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]EndpointModel{
			"glm-5": {As: "z-ai/glm-5", Context: 200000, Output: 32000, Images: true, Efforts: []string{"low", "high", "off"},
				Price: &Price{Input: 0.6, Output: 2.2, CacheRead: 0.11, CacheWrite: 0.7}},
			// A missing price for cached tokens is the input price, never 0; one that is written as 0 is 0.
			"plain":      {As: "plain", Context: 1, Output: 1, Price: &Price{Input: 0.2, Output: 0.8, CacheRead: 0.2, CacheWrite: 0.2}},
			"free-cache": {As: "free-cache", Context: 1, Output: 1, Price: &Price{Input: 0.2, Output: 0.8, CacheRead: 0, CacheWrite: 0.2}},
		}
		if got := f.Endpoints["openrouter"].Models; !reflect.DeepEqual(got, want) {
			t.Errorf("openrouter = %+v, want %+v", got, want)
		}
		want = map[string]EndpointModel{
			"glm-5":  {As: "glm-5", Context: 262144, Output: 32768},
			"priced": {As: "priced", Context: 8, Output: 4, Efforts: []string{}, Price: &Price{}},
		}
		if got := f.Endpoints["home"].Models; !reflect.DeepEqual(got, want) {
			t.Errorf("home = %+v, want %+v", got, want)
		}
	})
	const at = "endpoints.home.models.m"
	for name, c := range map[string]struct{ model, want string }{
		"nothing":                 {"m: ", at},
		"no context":              {"m: {output: 1}", at + ".context"},
		"no output":               {"m: {context: 1}", at + ".output"},
		"context of zero":         {"m: {context: 0, output: 1}", at + ".context"},
		"context below zero":      {"m: {context: -1, output: 1}", at + ".context"},
		"context as a fraction":   {"m: {context: 1.5, output: 1}", at + ".context"},
		"context as text":         {"m: {context: 200k, output: 1}", at + ".context"},
		"context that is huge":    {"m: {context: 1000000001, output: 1}", at + ".context"},
		"context beyond a number": {"m: {context: 99999999999999999999999, output: 1}", at + ".context"},
		"context infinite":        {"m: {context: .inf, output: 1}", at + ".context"},
		"output of zero":          {"m: {context: 1, output: 0}", at + ".output"},
		"output below zero":       {"m: {context: 1, output: -5}", at + ".output"},
		"output that is huge":     {"m: {context: 1, output: 1e300}", at + ".output"},
		"output not a number":     {"m: {context: 1, output: .nan}", at + ".output"},
		"images as a word":        {"m: {context: 1, output: 1, images: \"yes\"}", at + ".images"},
		"an unknown fact":         {"m: {context: 1, output: 1, quant: q8}", at + ".quant"},
		"as empty":                {"m: {as: \"\", context: 1, output: 1}", at + ".as"},
		"as with a line break":    {"m: {as: \"a\\nb\", context: 1, output: 1}", at + ".as"},
		"as with a space at end":  {"m: {as: \"a \", context: 1, output: 1}", at + ".as"},
		"as with a hidden letter": {"m: {as: \"a\\u200bb\", context: 1, output: 1}", at + ".as"},
		"an unknown effort":       {"m: {context: 1, output: 1, efforts: [max]}", at + ".efforts"},
		"an effort in capitals":   {"m: {context: 1, output: 1, efforts: [High]}", at + ".efforts"},
		"an effort twice":         {"m: {context: 1, output: 1, efforts: [low, low]}", at + ".efforts"},
		"efforts as one word":     {"m: {context: 1, output: 1, efforts: low}", at + ".efforts"},
		"a name with a place":     {"openrouter/m: {context: 1, output: 1}", `endpoints.home.models: "openrouter/m" is not`},
		"a name in capitals":      {"GLM: {context: 1, output: 1}", `endpoints.home.models: "GLM" is not`},
		"an empty name":           {"\"\": {context: 1, output: 1}", `endpoints.home.models: "" is not`},
		"a price with no input":   {"m: {context: 1, output: 1, price: {output: 1}}", at + ".price"},
		"a price with no output":  {"m: {context: 1, output: 1, price: {input: 1}}", at + ".price"},
		"a price below zero":      {"m: {context: 1, output: 1, price: {input: -1, output: 1}}", at + ".price.input"},
		"an unknown price":        {"m: {context: 1, output: 1, price: {input: 1, output: 1, discount: 1}}", at + ".price.discount"},
	} {
		t.Run(name, func(t *testing.T) { refusedEndpoints(t, home+"{"+c.model+"}}\n", c.want) })
	}
	t.Run("models as a list", func(t *testing.T) { refusedEndpoints(t, home+"[m]}\n", "endpoints.home.models") })
	t.Run("models on claude", func(t *testing.T) {
		for _, models := range []string{"{opus: {context: 1, output: 1}}", "{}"} {
			refusedEndpoints(t, "  claude: {models: "+models+"}\n", "endpoints.claude.models")
		}
	})
	for name, c := range map[string]struct{ price, want string }{
		"no price":              {"", "price"},
		"input of zero":         {"{input: 0, output: 1}", "price.input"},
		"output of zero":        {"{input: 1, output: 0}", "price.output"},
		"input of minus zero":   {"{input: -0.0, output: 1}", "price.input"},
		"input too small":       {"{input: 1e-400, output: 1}", "price.input"},
		"input below zero":      {"{input: -0.1, output: 1}", "price.input"},
		"input not a number":    {"{input: .nan, output: 1}", "price.input"},
		"output infinite":       {"{input: 1, output: .inf}", "price.output"},
		"output huge":           {"{input: 1, output: 1e300}", "price.output"},
		"output beyond a float": {"{input: 1, output: 1e999}", "price.output"},
		"input as text":         {"{input: \"1\", output: 1}", "price.input"},
		"input above the most":  {"{input: 1000001, output: 1}", "price.input"},
		"cache_read above it":   {"{input: 1, output: 1, cache_read: 1000001}", "price.cache_read"},
		"cache_write above it":  {"{input: 1, output: 1, cache_write: 1000001}", "price.cache_write"},
		"cache_read below zero": {"{input: 1, output: 1, cache_read: -1}", "price.cache_read"},
		"cache_write not a one": {"{input: 1, output: 1, cache_write: .nan}", "price.cache_write"},
		"cache_read as nothing": {"{input: 1, output: 1, cache_read: }", "price.cache_read"},
	} {
		for _, endpoint := range []string{"openrouter: {", "far: {url: https://far.example, ", "home: {url: http://localhost, paid: true, "} {
			t.Run(name+" at "+endpoint, func(t *testing.T) {
				price := ""
				if c.price != "" {
					price = ", price: " + c.price
				}
				place, _, _ := strings.Cut(endpoint, ":")
				refusedEndpoints(t, "  "+endpoint+"models: {m: {context: 1, output: 1"+price+"}}}\n", "endpoints."+place+".models.m."+c.want)
			})
		}
	}
}

func TestTheEffortOfARole(t *testing.T) {
	for name, c := range map[string]struct {
		listed []string
		role   string
		want   string // "" for none
	}{
		"the role's word":                    {[]string{"low", "medium", "high", "off"}, "low", "low"},
		"the role's off":                     {[]string{"low", "off"}, "off", "off"},
		"none set, all listed":               {[]string{"low", "medium", "high", "off"}, "", "high"},
		"none set, in another order":         {[]string{"off", "high", "low"}, "", "high"},
		"none set, no high":                  {[]string{"off", "low", "medium"}, "", "medium"},
		"none set, low and off":              {[]string{"off", "low"}, "", "low"},
		"none set, only off":                 {[]string{"off"}, "", "off"},
		"none set, none listed":              {nil, "", ""},
		"a word where none is listed":        {nil, "high", ""},
		"a word where an empty list is":      {[]string{}, "medium", ""},
		"off where none is listed":           {nil, "off", ""},
		"a model that no entry names":        {EndpointModel{}.Efforts, "low", ""},
		"one word listed, and the role's so": {[]string{"medium"}, "medium", "medium"},
	} {
		if got, err := (EndpointModel{Efforts: c.listed}).Effort(c.role); err != nil || got != c.want {
			t.Errorf("%s: Effort(%q) = %q, %v, want %q", name, c.role, got, err, c.want)
		}
	}
	for name, c := range map[string]struct {
		listed []string
		role   string
	}{
		"a word that is not listed": {[]string{"low", "high"}, "medium"},
		"off that is not listed":    {[]string{"low", "high"}, "off"},
		"high where only off is":    {[]string{"off"}, "high"},
		"a word of no list":         {[]string{"low", "high"}, "max"},
		"another letter case":       {[]string{"low", "high"}, "High"},
	} {
		got, err := EndpointModel{Efforts: c.listed}.Effort(c.role)
		if err == nil || got != "" || !strings.Contains(err.Error(), `"`+c.role+`"`) || !strings.Contains(err.Error(), strings.Join(c.listed, ", ")) {
			t.Errorf("%s: Effort(%q) = %q, %v, want a refusal that names the word and the list", name, c.role, got, err)
		}
	}
}

// The endpoints decide whether the caps count dollars, never a role's agent or the name of its model.
func TestAPaidEndpointNeedsADollarCap(t *testing.T) {
	const model = "models: {m: {context: 1, output: 1, price: {input: 1, output: 1}}}"
	for name, c := range map[string]struct {
		endpoints string
		paid      string // the endpoint that the refusal names; "" for no dollar cap needed
	}{
		"openrouter with a model":             {"openrouter: {" + model + "}", "openrouter"},
		"an own one that says nothing":        {"far: {url: https://far.example, " + model + "}", "far"},
		"an own one that says paid":           {"home: {url: http://localhost, paid: true, " + model + "}", "home"},
		"a paid one beside others":            {"claude: {}\n  home: {url: http://localhost, paid: false, " + model + "}\n  openrouter: {" + model + "}", "openrouter"},
		"an own one that is not paid":         {"home: {url: http://localhost, paid: false, " + model + "}", ""},
		"claude":                              {"claude: {}", ""},
		"a paid one that serves no model":     {"openrouter: {}", ""},
		"a paid one whose list has no models": {"far: {url: https://far.example, models: {}}", ""},
	} {
		t.Run(name, func(t *testing.T) {
			// A role on opencode asks for no dollar cap by itself.
			y := "roles:\n  r: { agent: opencode, model: m }\n" + sandboxBlock + "endpoints:\n  " + c.endpoints + "\n"
			f, err := ParseFactory("factory.yaml", []byte(y+fullCaps), ad)
			if c.paid == "" {
				if err != nil || f.PaysPerToken() {
					t.Fatalf("ParseFactory() = %+v, %v, want it read, with no dollars counted", f, err)
				}
				return
			}
			var ce *CapsError
			if !errors.As(err, &ce) || !ce.Paid || len(ce.Missing) != 2 || ce.Missing[0] != "budget.per_run.usd (endpoint "+c.paid+" is paid)" ||
				ce.Missing[1] != "budget.per_day.usd (endpoint "+c.paid+" is paid)" {
				t.Fatalf("ParseFactory() = %v, want a *CapsError that asks for usd and names %s", err, c.paid)
			}
			f, err = ParseFactory("factory.yaml", []byte(y+paidCaps), ad)
			if err != nil || !f.PaysPerToken() {
				t.Errorf("with dollar caps: %+v, %v, want it read, with dollars counted", f, err)
			}
		})
	}
	// The refusal of the caps names an endpoint, so a name is judged before it.
	_, err := ParseFactory("factory.yaml", []byte(scriptedRoles+"endpoints: {\"https://me:pl4nted@far.example\": {"+model+"}}\n"), ad)
	if err == nil || strings.Contains(err.Error(), "pl4nted") || !strings.Contains(err.Error(), "is not an endpoint's name") {
		t.Errorf("a password in a name: ParseFactory() = %v", err)
	}
}

// oldConfig is a config from before endpoints, with every old block and key.
const oldConfig = `
roles:
  planner: { agent: claude-code, model: opus }
  reviewer: { agent: opencode, model: openrouter/z-ai/glm-5, images: true, price: { input: 0.6, output: 2.2 } }
  writer: { agent: opencode, model: local/qwen, reasoning: low }
credentials:
  claude: { command: [op, read, pl4nted] }
  openrouter: { command: [op, pl4nted] }
models:
  file: /home/ana/models.yaml
` + paidCaps + sandboxBlock

func TestAnOldBlockIsRefused(t *testing.T) {
	const role = "roles:\n  r: { agent: opencode, model: m"
	base := fullCaps + sandboxBlock
	// Each refusal names the key and shows the new lines; put back into a config, with values, they are read.
	values := strings.NewReplacer("<program>", "op", "<argument>", "read", "<port>", "8088", "<model>", "m", "<endpoint>", "openrouter",
		"<tokens>", "1000", "<dollars>", "1", "<name>", "z-ai/m", "<role>", "r", "<agent>", "opencode")
	for name, c := range map[string]struct {
		y    string
		want []string
	}{
		"credentials": {role + " }\ncredentials: { claude: { command: [op, pl4nted] } }\n",
			[]string{"credentials: gone", "endpoints:", "claude:", "credential: {command: [<program>, <argument>]}"}},
		"credentials of openrouter":             {role + " }\ncredentials: { openrouter: { command: [pl4nted] } }\n", []string{"credentials: gone", "openrouter:", "credential:"}},
		"credentials with nothing":              {role + " }\ncredentials:\n", []string{"credentials: gone", "claude:", "openrouter:"}},
		"credentials of a shape that never was": {role + " }\ncredentials: [pl4nted]\n", []string{"credentials: gone", "endpoints:"}},
		"models":                                {role + " }\nmodels: { file: /home/ana/models.yaml }\n", []string{"models: gone", "url: http://127.0.0.1:<port>/v1", "paid: false", "<model>: {context: <tokens>, output: <tokens>}"}},
		"models with nothing":                   {role + " }\nmodels:\n", []string{"models: gone", "endpoints:"}},
		"a price":                               {role + ", price: { input: 1, output: 1 } }\n", []string{"roles.r.price: gone", "price: {input: <dollars>, output: <dollars>}"}},
		"images":                                {role + ", images: true }\n", []string{"roles.r.images: gone", "images: true"}},
		"images that say no":                    {role + ", images: false }\n", []string{"roles.r.images: gone"}},
		"a model at openrouter":                 {"roles:\n  r: { agent: opencode, model: openrouter/z-ai/glm-5 }\n", []string{"roles.r.model:", "model: <model>", "as: <name>"}},
		"a local model":                         {"roles:\n  r: { agent: opencode, model: local/qwen }\n", []string{"roles.r.model:", "model: <model>"}},
		"a merge key brings them":               {"roles:\n  r: &r { agent: opencode, model: m, images: true }\n  s: { <<: *r }\n", []string{"roles.r.images, roles.s.images: gone"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseFactory("factory.yaml", []byte(c.y+base), ad)
			if err == nil {
				t.Fatal("ParseFactory() = nil, want a refusal")
			}
			var ce *CapsError
			if errors.As(err, &ce) || strings.Contains(err.Error(), "pl4nted") {
				t.Errorf("ParseFactory() = %v", err)
			}
			for _, w := range append(c.want, "factory.yaml: ") {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("ParseFactory() = %v, want %q in it", err, w)
				}
			}
			_, lines, _ := strings.Cut(err.Error(), ":\n")
			lines = values.Replace(lines) + "\n"
			if !strings.Contains(lines, "roles:") {
				lines += role + " }\n"
			}
			f, err := ParseFactory("factory.yaml", []byte(lines+paidCaps+sandboxBlock), ad)
			if err != nil || len(f.Endpoints) == 0 {
				t.Errorf("the new lines are not read: %v\n%s", err, lines)
			}
		})
	}
	t.Run("all at once", func(t *testing.T) {
		_, err := ParseFactory("factory.yaml", []byte(oldConfig), ad)
		for _, w := range []string{"credentials: gone", "models:", "roles.reviewer.images, roles.reviewer.price:", "roles.reviewer.model, roles.writer.model:"} {
			if err == nil || !strings.Contains(err.Error(), w) {
				t.Errorf("ParseFactory() = %v, want %q in it", err, w)
			}
		}
		if err != nil && strings.Contains(err.Error(), "pl4nted") {
			t.Errorf("the message shows a command: %v", err)
		}
	})
	t.Run("the schema has none of them", func(t *testing.T) {
		doc, err := decodeYAML("factory.yaml", []byte(oldConfig))
		if err != nil {
			t.Fatal(err)
		}
		err = validate("factory.yaml", "factory.schema.json", doc)
		for _, key := range []string{"'credentials'", "'models'", "'price'", "'images'"} {
			if err == nil || !strings.Contains(err.Error(), key) {
				t.Errorf("validate() = %v, want %s refused", err, key)
			}
		}
	})
	t.Run("a password in a role's name", func(t *testing.T) {
		_, err := ParseFactory("factory.yaml", []byte("roles: {\"https://me:pl4nted@h.example\": {agent: opencode, model: m, images: true}}\n"+base), ad)
		if err == nil || strings.Contains(err.Error(), "pl4nted") {
			t.Errorf("ParseFactory() = %v", err)
		}
	})
}

func TestTheConfigOfAnOldRunIsRead(t *testing.T) {
	f, err := ParseFactoryOfOldRun("factory.yaml", []byte(oldConfig+trackerToken+"gates: { plan: stop }\nmode: unattended\n"), ad)
	if err != nil {
		t.Fatal(err)
	}
	if f.Roles["reviewer"].Model != "openrouter/z-ai/glm-5" || f.Roles["writer"].Reasoning != "low" || f.Sandbox == nil ||
		len(f.Trackers) != 1 || f.Budget.PerDay.USD != 2 || f.Mode != "unattended" || f.Gates["plan"] != "stop" {
		t.Errorf("the rest of the config was not read: %+v", f)
	}
	// Such a config starts nothing, so what is gone is dropped: no command of a credential comes out of it.
	if f.Credentials != nil || f.Models != nil || f.Roles["reviewer"].Price != nil || f.Roles["reviewer"].Images {
		t.Errorf("an old block came through: %+v", f)
	}
	t.Run("a new config reads the same with both", func(t *testing.T) {
		y := []byte(scriptedRoles + paidCaps + "endpoints: { openrouter: { credential: { env: K }, models: { m: { context: 2e5, output: 1, price: { input: 0.1, output: 1 } } } } }\n" +
			"run_name: { reference: { pattern: \"(\\\\d+)<é\\u2028\" } }\nwait: 12h\n")
		a, err := ParseFactory("factory.yaml", y, ad)
		if err != nil {
			t.Fatal(err)
		}
		if b, err := ParseFactoryOfOldRun("factory.yaml", y, ad); err != nil || !reflect.DeepEqual(a, b) {
			t.Errorf("ParseFactoryOfOldRun() = %+v, %v, want %+v", b, err, a)
		}
	})
	t.Run("each value is read as it stands", func(t *testing.T) { // the same text as in a config that has no old key
		for _, model := range []string{"2024-01-01", `"a\x85b"`, `"a\x7fb"`, `"a\ufffeb"`} {
			role := "roles:\n  r: { agent: scripted, options: { script: s }, model: " + model
			a, err := ParseFactory("factory.yaml", []byte(role+" }\n"+fullCaps), ad)
			if err != nil {
				t.Fatalf("%s: %v", model, err)
			}
			b, err := ParseFactoryOfOldRun("factory.yaml", []byte(role+", images: true }\n"+fullCaps+"credentials: { claude: { command: [op] } }\n"), ad)
			if err != nil || !reflect.DeepEqual(a, b) {
				t.Errorf("%s: ParseFactoryOfOldRun() = %+v, %v, want %+v", model, b, err, a)
			}
		}
	})
	for name, y := range map[string]string{
		"an unknown key":        oldConfig + "gpu: 1\n",
		"an unknown role key":   strings.Replace(oldConfig, "images: true", "image: true", 1),
		"no caps":               strings.Replace(oldConfig, "budget:", "budgets:", 1),
		"a bent endpoint":       oldConfig + "endpoints: { openrouter: { paid: false } }\n",
		"a non-string key":      oldConfig + "1: x\n",
		"two documents":         oldConfig + "---\nmode: unattended\n",
		"a key that is twice":   oldConfig + "credentials: {}\n",
		"roles that are a list": "roles: [a]\n" + fullCaps,
	} {
		if _, err := ParseFactoryOfOldRun("factory.yaml", []byte(y), ad); err == nil {
			t.Errorf("%s: ParseFactoryOfOldRun() = nil, want a refusal", name)
		}
	}
}
