# AGENTS.md: gungnir

The contract: Go interface types and JSON schemas for ledger events, `graph.yaml`, `pack.yaml` and `factory.yaml`.

Follow the Yggdrasil invariants:
<https://github.com/ouroboric-dev/yggdrasil/blob/main/AGENTS.md#invariants>
This file only adds rules for this repo.

## This repo

- Build and test: `go test ./...`. Lint: `go vet ./...`.
- One test (OU-WI-10): `go test -run '^TestName$' ./pkg/` (add `/Sub$` after the test name for one subtest); the full run stays the CI verdict.
- Every interface and schema lives here. A change here comes with a PR in each affected component
  (spec §1).
- Architecture: `docs/architecture.md`.

## Standards

This repo obeys these standards, merged from the top down. A lower one may add or tighten, never loosen.

1. [Ouroboric](https://github.com/ouroboric-dev/ouroboric/blob/main/standards/README.md)
2. [Yggdrasil](https://github.com/ouroboric-dev/yggdrasil/blob/main/standards/README.md)
