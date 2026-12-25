---
title: Hvergelmir
status: accepted
date: 2026-12-11
related: [../README.md, baseline.yaml, ../../docs/1-company/design/2026-12-11-tree-and-standards-design.md]
style: spec
---

# Hvergelmir: what gnaws at the roots

In the myth, the dragon Níðhöggr gnaws the root from below. In Ouroboric, Hvergelmir is what gnaws at the tree,
and the guardrails that defend it.

## What a guardrail is

A guardrail is a path that a factory run must not change without a person. Each repo names its guarded paths in
`guardrails.yaml`, with the reason for each. When a run changes a guarded path, it stops at `guardrail-change`.
No mode passes that stop alone.

## Where Hvergelmir lives

| Place | What |
| --- | --- |
| `standards/hvergelmir/` (central) | what a guardrail is; `baseline.yaml`; the threat model; a tool that maps and checks every `guardrails.yaml` |
| every node | its `guardrails.yaml` |
| every run | the stop `guardrail-change` |

## How a run uses a guardrail

1. Before a task's work lands, Odin compares every changed path with the list: added, changed, deleted, and both
   sides of a rename.
2. Odin reads the list as it stood at the task's starting commit, never the task's own. A task can't take a path
   off the list and get through in the same change.
3. A match stops at `guardrail-change`. It names each path with its reason.
4. The list guards itself. `guardrails.yaml` is always guarded, without being written in it. Removing or emptying
   it stops too.
5. The merged `baseline.yaml` of the chain adds its paths to every repo below. A repo's own `guardrails.yaml` adds
   its entries to the merged baseline. It can't remove one.
6. A repo with no file, and no baseline above it, guards nothing.
7. A submodule path, such as `products/yggdrasil`, matches a move of that submodule's pointer. Odin knows which
   paths are submodules.
8. Odin counts the tests that the optional `suite:` names. A change that lowers the count stops at
   `guardrail-change`.

Every `graph.yaml` in `voluspa` is guarded whole. A change proposal adds a new graph instead of changing an
existing one, so a stop means someone truly changed a graph in use.

## The first lists

These are the first lists, to be confirmed in stage 1's spec.

| Repo | Guarded |
| --- | --- |
| `ouroboric` | `standards/**`, `products/yggdrasil` (the release) |
| `yggdrasil` | `umbrella.yaml`, `.gitmodules`, `go.work`, `standards/**` |
| `gungnir` | `gate.go`, `sandbox*.go`, `schema/**` |
| `odin` | the gates, landing, ledger, locks and guards |
| `gleipnir` | `sandbox/**`, `checks/**`, `scan/**` |
| `voluspa` | `**/graph.yaml` |
| each realm | `devcontainer/checks/**`, `devcontainer/Containerfile` |
| `jormungandr`, `havamal` | the baseline only |

## The baseline

[`baseline.yaml`](baseline.yaml) lists the guarded paths that every repo below this level guards. A lower baseline
holds every entry of the one above. A list compares as exact strings, so a narrower glob counts as a missing
entry. A limit may only be stricter, and a MUST can't become a SHOULD. Globs match paths relative to each repo's
root.

## OU-HV-01 (MUST) Each repo names its guarded paths in guardrails.yaml

Tightens: none

A repo that guards anything lists its guarded paths in `guardrails.yaml` at the repo's root. Each entry has a
`path` and a `why`. The file may be absent only in a repo that guards nothing beyond the baseline.

## OU-HV-02 (MUST) Every repo guards its CI

Tightens: none

Every repo guards `.github/workflows/**`. The baseline holds this entry, so every repo below inherits it. A change
to a required check then stops for a person.
