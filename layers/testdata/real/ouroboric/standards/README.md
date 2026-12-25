---
title: Standards
status: accepted
date: 2026-12-11
related: [../docs/1-company/design/2026-12-11-tree-and-standards-design.md, docs.md, writing.md]
style: spec
---

# Standards

This folder holds every rule that binds the tree below Ouroboric. It is the company umbrella's `standards/`. The
design is the [tree and standards design](../docs/1-company/design/2026-12-11-tree-and-standards-design.md).

## What a standard is

One line divides a standard from a doc. If a rule binds every node below and can be checked, it is a standard.
Otherwise it is a doc.

| | `docs/` | `standards/` |
| --- | --- | --- |
| Reach | the node it sits in | every node below |
| What it does | explains, records, directs | binds, and is checked |
| How it is written | prose for people, which agents read too | rules (MUST, SHOULD), each with its check where one is possible |
| How it changes | ordinary review | a guarded change |

The split is not by audience. Agents read design docs to build, and people read standards to understand.

## How levels add up

A node obeys every standard on its path from the root, merged from the top down. `odin` obeys Ouroboric's
standards and Yggdrasil's together.

A lower standard may add or tighten. It never loosens. A loosening exists only as an exception, recorded at the
level that owns the rule and approved by its owner (see [OU-UR-01](urd/README.md)).

A change to a standard stops for a person. In a factory run, `standards/**` is in every baseline, so the run stops
at `guardrail-change`. On GitHub, the pull request template asks: "Does this loosen any rule above?"

`check-standards` checks these rules in every repo's `lint`: rule headings, data files that merge one way,
exceptions and the chain. In an umbrella, it also checks each child it lists, at its pinned commit.

## Rules have stable IDs

Every rule is a heading of this form, with an optional `Tightens:` line under it:

```markdown
## YG-HV-01 (MUST) Every realm guards devcontainer/checks/**

Tightens: OU-HV-02
```

- The ID is `<level>-<area>-<number>`. `OU` is Ouroboric. An ID never changes and is never reused. Existing IDs keep their names (`RR-01` to `RR-27`).
- The word is MUST, SHOULD or MAY.
- `Tightens:` names the rule above that this rule makes stricter, or `none`.

## The three wells

Three wells run through the tree. Each has a central home here, and places elsewhere where its work happens. The
page of each well lists every place it has.

| Well | In Ouroboric | Page |
| --- | --- | --- |
| Urd | the record and the council: ledgers, approvals, decisions, exceptions | [`urd/`](urd/README.md) |
| Mímir | the benchmarks the factory is measured against | [the `mimir` repo's README](https://github.com/ouroboric-dev/mimir#readme) |
| Hvergelmir | what gnaws at the tree, and the guardrails that defend it | [`hvergelmir/`](hvergelmir/README.md) |

Mímir's page will move to `standards/mimir/` when the `mimir` repo becomes a submodule here.

## What this level adds

- The rules of [`urd/`](urd/README.md): `OU-UR-01`, `OU-UR-02`, `OU-UR-03`, `OU-UR-04`, and the exceptions to this level's rules in
  [`urd/exceptions.yaml`](urd/exceptions.yaml).
- The rules of [`hvergelmir/`](hvergelmir/README.md): `OU-HV-01` and `OU-HV-02`, and the baseline of guarded paths.
- The [docs standard](docs.md): how every node lays out and checks its docs, and `OU-DO-01`.
- The [writing styles](writing.md): which style each document uses.
- The [one-way-in standard](one-way-in.md): how people, agents and the factory use software, `OU-WI-01` to `OU-WI-11`.
