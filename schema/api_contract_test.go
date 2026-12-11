package schema

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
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
	want := []Operation{{ID: "getHealth", Method: "GET", Path: "/api/healthz"}, {ID: "getVersion", Method: "GET", Path: "/api/version"}}
	if !slices.Equal(ops, want) {
		t.Errorf("Operations() = %+v; want %+v, in the document's order", ops, want)
	}
	ops, err = readContract(t, "contract-ok-reasons-by-ref.json").Operations()
	if err != nil || len(ops) != 2 || ops[1] != (Operation{ID: "signUp", Method: "POST", Path: "/api/auth/signup"}) {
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
