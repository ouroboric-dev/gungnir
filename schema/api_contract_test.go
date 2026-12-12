package schema

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// The contract step's answer is read through Decode, as Odin reads it and as ygg-submit's check and submit run the
// same fixtures: one fixture for each refusal, the content smoke's contract, and a contract whose reasons are
// reached through $ref.
func TestTheAPIContractReadsItsFixtures(t *testing.T) {
	runFixtures(t, map[string]fixtureKind{"contract": {ContractAPI, roundTrip[APIContract]}})
}

func TestTheAPIContractIsAnAgentOutput(t *testing.T) {
	if !slices.Contains(Contracts(), ContractAPI) || !slices.Contains(agentOutputs, ContractAPI) {
		t.Fatalf("Contracts() and agentOutputs must list %s", ContractAPI)
	}
	if name, ok := ContractAPI.SchemaFile(); !ok || name != "contract.schema.json" {
		t.Errorf("ContractAPI.SchemaFile() = %q, %v; want contract.schema.json", name, ok)
	}
}

// readContract decodes a fixture of testdata/contracts as the contract step's answer.
func readContract(t *testing.T, name string) APIContract {
	t.Helper()
	data, err := os.ReadFile("testdata/contracts/" + name)
	if err != nil {
		t.Fatal(err)
	}
	c, err := Decode[APIContract](ContractAPI, data)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return c
}

func TestTheAPIContractListsItsOperations(t *testing.T) {
	ops, err := readContract(t, "contract-ok-content-smoke.json").Operations()
	if err != nil {
		t.Fatal(err)
	}
	want := []APIOperation{{ID: "getHealth", Method: "GET", Path: "/api/healthz"}, {ID: "getVersion", Method: "GET", Path: "/api/version"}}
	if !slices.Equal(ops, want) {
		t.Errorf("Operations() = %+v; want %+v, in the document's order", ops, want)
	}
	ops, err = readContract(t, "contract-ok-reasons-by-ref.json").Operations()
	if err != nil || len(ops) != 2 || ops[1] != (APIOperation{ID: "signUp", Method: "POST", Path: "/api/auth/signup"}) {
		t.Errorf("Operations() = %+v, %v; want getHealth and signUp", ops, err)
	}
	if ops, err := (&APIContract{}).Operations(); err == nil {
		t.Errorf("Operations() of an empty contract = %+v, nil; want an error", ops)
	}
}

// contractDoc is a valid contract with an error answer; each case below replaces one piece of it.
const contractDoc = `openapi: 3.1.0
info: {title: Example Studio API, version: 0.1.0}
paths:
  /api/healthz:
    get:
      operationId: getHealth
      responses:
        "200": {description: The server is up.}
  /api/version:
    get:
      operationId: getVersion
      responses:
        "200": {description: The server's version.}
        "503":
          description: The version is not known yet.
          content:
            application/json:
              schema:
                type: object
                required: [reason]
                properties:
                  reason: {type: string, const: not_ready}
`

func TestTheAPIContractRefusesWhatItCannotRead(t *testing.T) {
	if _, err := (&APIContract{OpenAPI: contractDoc}).Operations(); err != nil {
		t.Fatalf("the base document is refused: %v", err)
	}
	cases := []struct{ name, old, new, want string }{
		{"OpenAPI 3.0", "openapi: 3.1.0", "openapi: 3.0.3", "/openapi/openapi: the version is 3.0.3"},
		{"no version", "openapi: 3.1.0\n", "", "/openapi: the document has no openapi"},
		{"no info", "info: {title: Example Studio API, version: 0.1.0}\n", "", "/openapi: the document has no info"},
		{"no paths", "paths:", "webhooks:", "/openapi: the document has no paths"},
		{"two documents", "", "openapi: 3.1.0\n---\n", "/openapi: the text holds more than one YAML document"},
		{"a path twice", "  /api/version:\n", "  /api/healthz:\n", "/openapi: the document does not parse"},
		{"a scalar", contractDoc, "Example Studio", "/openapi: the document is not a mapping"},
		{"just /api", "/api/version:", "/api:", "/openapi/paths/~1api: the path /api is outside /api/"},
		{"an empty operationId", "operationId: getVersion", "operationId: \"\"", "/openapi/paths/~1api~1version/get: the operation GET /api/version has no operationId"},
		{"an operationId with spaces", "operationId: getVersion", "operationId: \" getVersion\"", "/openapi/paths/~1api~1version/get/operationId: the operationId \" getVersion\" has spaces around it"},
		{"an operationId over the most", "operationId: getVersion", "operationId: " + strings.Repeat("a", MaxOperationID+1),
			"/openapi/paths/~1api~1version/get/operationId: the operationId is 201 characters; the most is 200, as a plan task lists it"},
		{"an operationId with a dash", "operationId: getVersion", "operationId: get-version",
			"/openapi/paths/~1api~1version/get/operationId: the operationId get-version is not a letter then letters and digits; write it in camelCase, such as listGalleries"},
		{"an operationId with an underscore", "operationId: getVersion", "operationId: get_version", "the operationId get_version is not a letter then letters and digits"},
		{"an operationId that starts with a digit", "operationId: getVersion", "operationId: 2version", "the operationId 2version is not a letter then letters and digits"},
		{"an operationId with a letter not in ASCII", "operationId: getVersion", "operationId: getVersión", "the operationId getVersión is not a letter then letters and digits"},
		{"an operation with no responses", "      responses:\n        \"200\": {description: The server's version.}\n        \"503\":", "      x-answers:\n        \"503\":",
			"/openapi/paths/~1api~1version/get: the operation GET /api/version has no responses; declare each answer it gives, as the realm's checks read them"},
		{"an operation with empty responses", "      responses:\n        \"200\": {description: The server's version.}\n        \"503\":", "      responses: {}\n      x-answers:\n        \"503\":",
			"/openapi/paths/~1api~1version/get/responses: the operation GET /api/version has no responses; declare each answer it gives"},
		{"a lowercase 5xx", "\"503\":", "5xx:",
			"/openapi/paths/~1api~1version/get/responses/5xx: the answer 5xx of GET /api/version is a range in lower case; write 5XX, as the realm's checks read it"},
		{"a lowercase 2xx", "\"200\": {description: The server's version.}", "2xx: {description: The server's version.}",
			"/openapi/paths/~1api~1version/get/responses/2xx: the answer 2xx of GET /api/version is a range in lower case; write 2XX"},
		{"a mixed-case 4Xx", "\"503\":", "4Xx:", "the answer 4Xx of GET /api/version is a range in lower case; write 4XX"},
		{"two operationIds apart only by the first letter's case", "  /api/version:\n", "  /api/version/latest:\n    get:\n      operationId: GetVersion\n      responses:\n        \"200\": {description: The latest.}\n  /api/version:\n",
			"/openapi/paths/~1api~1version/get/operationId: the operationId getVersion differs from GetVersion (GET /api/version/latest) only in the case of its first letter; the realm names one test after both (TestCrossTenantGetVersion), so rename one"},
		{"a POST-only health route", "  /api/healthz:\n    get:", "  /api/healthz:\n    post:", "/openapi/paths: the operation GET /api/healthz is missing"},
		{"a 5XX with no body", "\"503\":\n          description: The version is not known yet.\n          content:", "5XX:\n          description: Down.\n          x-content:",
			"/openapi/paths/~1api~1version/get/responses/5XX: the error answer 5XX of GET /api/version has no reason code: it has no content"},
		{"a body with no schema", "              schema:\n", "              x-schema:\n",
			"/openapi/paths/~1api~1version/get/responses/503: the error answer 503 of GET /api/version has no reason code: application/json has no schema"},
		{"a free string", "{type: string, const: not_ready}", "{type: string}",
			"/openapi/paths/~1api~1version/get/responses/503: the error answer 503 of GET /api/version has no reason code: the schema of application/json has no required string property whose values are listed with enum or const"},
		{"an optional reason", "required: [reason]", "required: []", "has no reason code: the schema of application/json has no required string property"},
		{"a number", "{type: string, const: not_ready}", "{type: integer, enum: [1, 2]}", "has no reason code: the schema of application/json has no required string property"},
		{"two levels down", "required: [reason]\n                properties:\n                  reason: {type: string, const: not_ready}",
			"required: [a]\n                properties:\n                  a:\n                    type: object\n                    required: [b]\n                    properties:\n                      b:\n                        type: object\n                        required: [code]\n                        properties:\n                          code: {type: string, enum: [x]}",
			"has no reason code: the schema of application/json has no required string property"},
		{"a ref out of the document", "schema:\n                type: object", "schema:\n                $ref: \"errors.yaml#/Error\"\n                type: object",
			"has no reason code: the $ref errors.yaml#/Error is not in this document"},
		{"a ref to nothing", "schema:\n                type: object", "schema:\n                $ref: \"#/components/schemas/Error\"\n                type: object",
			"has no reason code: the $ref #/components/schemas/Error is not in this document"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc := contractDoc
			if c.old == "" {
				doc = c.new + doc
			} else {
				if !strings.Contains(doc, c.old) {
					t.Fatalf("the base document holds no %q", c.old)
				}
				doc = strings.Replace(doc, c.old, c.new, 1)
			}
			_, err := (&APIContract{OpenAPI: doc}).Operations()
			var ve *ValidationError
			if !errors.As(err, &ve) || ve.Contract != ContractAPI {
				t.Fatalf("Operations() error = %v; want a *ValidationError of %s", err, ContractAPI)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("the error does not hold %q: %v", c.want, err)
			}
		})
	}
}

// A YAML merge key (<<) is refused wherever it is, before any other rule: the realms' checks may read a merged mapping
// otherwise than this check does, so a merge could make a false refusal or a false pass. Each case gives one problem.
func TestTheAPIContractRefusesAMergeKeyAnywhere(t *testing.T) {
	const anchors = "x-shared:\n  op: &op {operationId: getVersion, responses: {\"200\": {description: V.}}}\n  bad: &bad {\"400\": {description: Bad.}}\n  reason: &reason {required: [reason]}\n"
	cases := []struct{ name, old, new, want string }{
		{"in a path item", "  /api/version:\n    get:", "  /api/version:\n    <<: {post: {operationId: bad-id}}\n    get:",
			"/openapi/paths/~1api~1version: the path item of /api/version holds a YAML merge key (<<); write it in place, so that the realm's checks read what it holds"},
		{"in an operation that it completes", "  /api/healthz:\n    get:\n      operationId: getHealth\n      responses:\n        \"200\": {description: The server is up.}\n  /api/version:\n    get:\n      operationId: getVersion\n      responses:\n        \"200\": {description: The server's version.}\n",
			"  /api/healthz:\n    get:\n      operationId: getHealth\n      responses:\n        \"200\": {description: The server is up.}\n  /api/version:\n    get:\n      <<: *op\n      x-old:\n        \"200\": {description: The server's version.}\n",
			"/openapi/paths/~1api~1version/get: the operation GET /api/version holds a YAML merge key (<<); write it in place"},
		{"in responses, with an error answer that has no reason", "        \"200\": {description: The server's version.}\n", "        \"200\": {description: The server's version.}\n        <<: *bad\n",
			"/openapi/paths/~1api~1version/get/responses: the mapping holds a YAML merge key (<<); write it in place"},
		{"in a schema", "                required: [reason]\n", "                <<: *reason\n",
			"/openapi/paths/~1api~1version/get/responses/503/content/application~1json/schema: the mapping holds a YAML merge key (<<); write it in place"},
		{"at the root", "info: {title: Example Studio API, version: 0.1.0}\n", "<<: {info: {title: Example Studio API, version: 0.1.0}}\n",
			"/openapi: the mapping holds a YAML merge key (<<); write it in place"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if !strings.Contains(contractDoc, c.old) {
				t.Fatalf("the base document holds no %q", c.old)
			}
			doc := anchors + strings.Replace(contractDoc, c.old, c.new, 1)
			_, err := (&APIContract{OpenAPI: doc}).Operations()
			var ve *ValidationError
			if !errors.As(err, &ve) || len(ve.Errors) != 1 || !strings.Contains(ve.Errors[0], c.want) {
				t.Fatalf("Operations() = %v; want one problem holding %q\n%s", err, c.want, doc)
			}
		})
	}
	// A quoted "<<" is a key like any other, not a merge.
	if _, err := (&APIContract{OpenAPI: "x-keys: {\"<<\": 1}\n" + contractDoc}).Operations(); err != nil {
		t.Errorf("a quoted << is refused: %v", err)
	}
}

// An operationId of MaxOperationID characters, counted as the plan's schema counts them, is read.
func TestTheAPIContractTakesAnOperationIdOfTheMost(t *testing.T) {
	id := strings.Repeat("a", MaxOperationID)
	ops, err := (&APIContract{OpenAPI: strings.Replace(contractDoc, "operationId: getVersion", "operationId: "+id, 1)}).Operations()
	if err != nil || len(ops) != 2 || ops[1].ID != id {
		t.Errorf("Operations() = %+v, %v; want the id of %d characters", ops, err, MaxOperationID)
	}
}

func TestTheAPIContractListsEveryProblem(t *testing.T) {
	doc := strings.NewReplacer("/api/healthz", "/healthz", "operationId: getVersion", "summary: The version").Replace(contractDoc)
	err := (&APIContract{OpenAPI: doc}).Check()
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("Check() = %v; want a *ValidationError", err)
	}
	for _, want := range []string{"outside /api/", "GET /api/healthz is missing", "has no operationId"} {
		if !slices.ContainsFunc(ve.Errors, func(e string) bool { return strings.Contains(e, want) }) {
			t.Errorf("the errors do not say %q: %q", want, ve.Errors)
		}
	}
	if (&APIContract{Blocked: nil}).Check() == nil {
		t.Error("Check() of a contract with no document and no blocked = nil; want an error")
	}
}

// contractHead and healthPath start a contract; a case of the test below adds its paths and its components.
const (
	contractHead = "openapi: 3.1.0\ninfo: {title: Example Studio API, version: 0.1.0}\npaths:\n"
	healthPath   = "  /api/healthz:\n    get:\n      operationId: getHealth\n      responses:\n        \"200\": {description: The server is up.}\n"
)

// errorAnswer is an operation GET /api/x whose one answer is the given error answer, at the indentation of a path.
func errorAnswer(status, answer string) string {
	return "  /api/x:\n    get:\n      operationId: getX\n      responses:\n        " + status + ":\n" + answer
}

// jsonBody is an error answer's description and its application/json body with the given schema lines.
func jsonBody(schema string) string {
	return "          description: Refused.\n          content:\n            application/json:\n              schema:\n" + schema
}

func TestTheAPIContractFollowsRefsAndMergesAllOf(t *testing.T) {
	reason := "                type: object\n                required: [code]\n                properties:\n                  code: {type: string, enum: [refused]}\n"
	cases := []struct {
		name, paths, components string
		health                  bool     // the paths hold their own health route
		want                    []string // empty: the contract is valid
	}{
		// A path item is written in place: the Go realm's authorisation rung reads the routes of each path item and
		// refuses a $ref, so a contract that binds every task holds none.
		{name: "a path item by $ref", paths: "  /api/x: {$ref: \"#/components/pathItems/X\"}\n",
			components: "  pathItems:\n    X:\n      post:\n        operationId: makeX\n",
			want:       []string{"/openapi/paths/~1api~1x: the path item of /api/x is a $ref to #/components/pathItems/X; write the path item in place, so that the realm's checks can read its routes"}},
		{name: "a path item by $ref to nothing", paths: "  /api/x: {$ref: \"#/components/pathItems/Y\"}\n",
			want: []string{"/openapi/paths/~1api~1x: the path item of /api/x is a $ref to #/components/pathItems/Y; write the path item in place"}},
		{name: "a path item by $ref beside an operation", paths: "  /api/x:\n    $ref: \"#/components/pathItems/X\"\n    get:\n      operationId: getX\n",
			components: "  pathItems:\n    X:\n      post:\n        operationId: makeX\n",
			want:       []string{"/openapi/paths/~1api~1x: the path item of /api/x is a $ref to #/components/pathItems/X; write the path item in place"}},
		{name: "the health route by $ref", health: true,
			paths:      "  /api/healthz: {$ref: \"#/components/pathItems/Health\"}\n",
			components: "  pathItems:\n    Health:\n      get:\n        operationId: getHealth\n        responses:\n          \"200\": {description: Up.}\n",
			want:       []string{"/openapi/paths/~1api~1healthz: the path item of /api/healthz is a $ref to #/components/pathItems/Health; write the path item in place"}},
		{name: "a default with a body and no reason", paths: errorAnswer("default", jsonBody("                type: object\n                properties:\n                  message: {type: string}\n")),
			want: []string{"/openapi/paths/~1api~1x/get/responses/default: the error answer default of GET /api/x has no reason code: the schema of application/json has no required string property"}},
		{name: "a default with a reason", paths: errorAnswer("default", jsonBody(reason))},
		{name: "a default with no body", paths: errorAnswer("default", "          description: Unexpected.\n")},
		{name: "an uppercase 4XX", paths: errorAnswer("4XX", "          description: Bad.\n"),
			want: []string{"the error answer 4XX of GET /api/x has no reason code: it has no content"}},
		{name: "a lowercase 4xx", paths: errorAnswer("4xx", "          description: Bad.\n"),
			want: []string{"the answer 4xx of GET /api/x is a range in lower case; write 4XX"}},
		{name: "a type list", paths: errorAnswer("\"409\"", jsonBody("                type: object\n                required: [code]\n                properties:\n                  code: {type: [string], enum: [taken]}\n"))},
		{name: "a $ref in a circle", paths: errorAnswer("\"409\"", jsonBody("                $ref: \"#/components/schemas/A\"\n")),
			components: "  schemas:\n    A: {$ref: \"#/components/schemas/B\"}\n    B: {$ref: \"#/components/schemas/A\"}\n",
			want:       []string{"has no reason code: the $ref #/components/schemas/A goes round in a circle"}},
		{name: "a nested error that is not required", paths: errorAnswer("\"409\"", jsonBody("                type: object\n                properties:\n                  error:\n                    type: object\n                    required: [code]\n                    properties:\n                      code: {type: string, enum: [taken]}\n")),
			want: []string{"has no reason code: the schema of application/json has no required string property"}},
		{name: "a second media type with no reason", paths: errorAnswer("\"409\"", jsonBody(reason)+"            text/plain:\n              schema: {type: string}\n"),
			want: []string{"has no reason code: the schema of text/plain has no required string property"}},
		{name: "a reason in allOf", paths: errorAnswer("\"409\"", jsonBody("                allOf:\n                  - {$ref: \"#/components/schemas/Base\"}\n                  - type: object\n                    required: [code]\n")),
			components: "  schemas:\n    Base:\n      type: object\n      properties:\n        code: {$ref: \"#/components/schemas/Reason\"}\n    Reason: {type: string, enum: [taken]}\n"},
		{name: "a nested error in allOf", paths: errorAnswer("\"409\"", jsonBody("                type: object\n                required: [error]\n                properties:\n                  error:\n                    allOf:\n                      - {$ref: \"#/components/schemas/Body\"}\n")),
			components: "  schemas:\n    Body:\n      type: object\n      required: [code]\n      properties:\n        code: {type: string, const: taken}\n"},
		{name: "a reason in oneOf", paths: errorAnswer("\"409\"", jsonBody("                oneOf:\n                  - type: object\n                    required: [code]\n                    properties:\n                      code: {type: string, enum: [taken]}\n")),
			want: []string{"put the reason code in properties and required, not inside oneOf or anyOf"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc := contractHead
			if !c.health {
				doc += healthPath
			}
			doc += c.paths
			if c.components != "" {
				doc += "components:\n" + c.components
			}
			ops, err := (&APIContract{OpenAPI: doc}).Operations()
			if len(c.want) == 0 {
				if err != nil {
					t.Fatalf("a valid contract is refused: %v\n%s", err, doc)
				}
				if len(ops) == 0 || ops[0] != (APIOperation{ID: "getHealth", Method: "GET", Path: HealthPath}) {
					t.Errorf("Operations() = %+v; want getHealth first", ops)
				}
				return
			}
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("Operations() error = %v; want a *ValidationError\n%s", err, doc)
			}
			for _, want := range c.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the error does not hold %q: %v", want, err)
				}
			}
		})
	}
	// An operation given by a YAML alias is read: here its id is then used twice.
	ops, err := (&APIContract{OpenAPI: contractHead + healthPath + "  /api/x:\n    post: &make\n      operationId: makeX\n      responses: {\"201\": {description: Made.}}\n  /api/y:\n    put: *make\n"}).Operations()
	if err == nil || !strings.Contains(err.Error(), "the operationId makeX is used twice") {
		t.Errorf("Operations() = %+v, %v; want the operation behind the alias read, and its id refused as used twice", ops, err)
	}
	// A whole path item given by a YAML alias is read and taken: the realm's checks decode YAML, which resolves the
	// alias, so they read the routes it holds. Only a $ref and a merge key (TestTheAPIContractRefusesAMergeKeyAnywhere) are refused.
	ops, err = (&APIContract{OpenAPI: "openapi: 3.1.0\ninfo: {title: Example Studio API, version: 0.1.0}\nx-items:\n  y: &y\n    get:\n      operationId: getY\n      responses: {\"200\": {description: Y.}}\npaths:\n" + healthPath + "  /api/y: *y\n"}).Operations()
	if err != nil || len(ops) != 2 || ops[1] != (APIOperation{ID: "getY", Method: "GET", Path: "/api/y"}) {
		t.Errorf("Operations() = %+v, %v; want getY from the path item behind the alias", ops, err)
	}
}

func TestTheAPIContractCountsBytes(t *testing.T) {
	// Each é is one character and two bytes: the text is within the schema's characters and over the bytes.
	text := contractDoc + "# " + strings.Repeat("é", MaxAPIContractBytes/2) + "\n"
	if n := utf8.RuneCountInString(text); n > MaxAPIContractBytes {
		t.Fatalf("the text has %d characters; it must be within the schema's %d", n, MaxAPIContractBytes)
	}
	data, err := json.Marshal(APIContract{OpenAPI: text})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode[APIContract](ContractAPI, data); err == nil || !strings.Contains(err.Error(), "/openapi: the text is") {
		t.Errorf("Decode() error = %v; want it to say the text is over the bytes", err)
	}
}

// A schema reached on many paths of its allOf is merged once: a model that writes a cycle or a repeated member by
// mistake must not stall check and submit.
func TestTheAPIContractMergesEachSchemaOnce(t *testing.T) {
	body := jsonBody("                $ref: \"#/components/schemas/A\"\n")
	cases := map[string]string{
		"a cycle of three members": "  schemas:\n    A: {allOf: [{$ref: \"#/components/schemas/A\"}, {$ref: \"#/components/schemas/A\"}, {$ref: \"#/components/schemas/A\"}]}\n",
		"a chain of three times":   "",
	}
	var chain strings.Builder
	chain.WriteString("  schemas:\n")
	for i := range 20 {
		next := fmt.Sprintf("{$ref: \"#/components/schemas/S%d\"}", i+1)
		name := fmt.Sprintf("S%d", i)
		if i == 0 {
			name = "A"
		}
		fmt.Fprintf(&chain, "    %s: {allOf: [%s, %s, %s]}\n", name, next, next, next)
	}
	chain.WriteString("    S20: {type: object}\n")
	cases["a chain of three times"] = chain.String()
	for name, components := range cases {
		t.Run(name, func(t *testing.T) {
			doc := contractHead + healthPath + errorAnswer("\"409\"", body) + "components:\n" + components
			done := make(chan error, 1)
			go func() {
				_, err := (&APIContract{OpenAPI: doc}).Operations()
				done <- err
			}()
			select {
			case err := <-done:
				if err == nil || !strings.Contains(err.Error(), "has no required string property") {
					t.Errorf("Operations() error = %v; want no reason code", err)
				}
			case <-time.After(time.Second):
				t.Fatal("Operations() did not end within a second")
			}
		})
	}
}

// Under allOf every definition of a property applies, so a property is a reason code when any of them lists its values.
func TestTheAPIContractReadsEveryDefinitionOfAProperty(t *testing.T) {
	body := jsonBody("                type: object\n                required: [code]\n                properties:\n                  code: {type: string}\n" +
		"                allOf:\n                  - properties:\n                      code: {enum: [refused]}\n")
	if _, err := (&APIContract{OpenAPI: contractHead + healthPath + errorAnswer("\"409\"", body)}).Operations(); err != nil {
		t.Errorf("a reason code given by the second definition is refused: %v", err)
	}
}
