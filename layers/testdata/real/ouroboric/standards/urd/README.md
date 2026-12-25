---
title: Urd
status: accepted
date: 2026-12-11
related: [../README.md, ../../docs/1-company/design/2026-12-11-tree-and-standards-design.md]
style: spec
---

# Urd: the record and the council

In the myth, the gods hold council at Urd's well each day. The three Norns water the tree from it, so it does not
rot. In Ouroboric, Urd is the record and the council: ledgers, approvals, decisions and exceptions.

## Where Urd lives

| Place | What |
| --- | --- |
| `standards/urd/` (central) | how a decision is recorded; who approves which approval point; `exceptions.yaml` |
| `docs/6-journal/` (each company) | the company's decisions and lessons |
| `docs/2-engineering/changes/` (each product) | each change's proposal, delta and tasks |
| `.factory/runs/<id>/` (each L1) | each run's ledger and approvals |
| `.impeccable/records/` (each repo whose UI Impeccable reviews) | Impeccable's critique and audit reports, as written |

The journal stays in `docs/6-journal/`. It is a record, not a standard. This folder says how records are kept.
The records stay where they are made.

## Impeccable's reports

Impeccable writes each critique and audit to `.impeccable/critique/` or `.impeccable/audit/`. Those folders are its
local state, which it keeps out of git, and `polish` later changes a report there (it marks a critique `closed`).
The record is a copy in `.impeccable/records/<critique|audit>/`, under the same name:

- `scripts/impeccable-record.py` makes it, with its context sidecar. The rules, the sidecar's fields, the
  comparison rule, the index and how to record are in [Impeccable records and their context](impeccable.md).
- Record a review in the same pull request as the work it measured.
- In git, `.impeccable/` keeps `design.json` (DESIGN.md's sidecar), `records/` and `critique/ignore.md` (the
  findings a critique drops), and ignores everything else:

  ```gitignore
  /.impeccable/*
  !/.impeccable/design.json
  !/.impeccable/records/
  !/.impeccable/critique/
  /.impeccable/critique/*
  !/.impeccable/critique/ignore.md
  ```

- A record keeps Impeccable's own Markdown, so markdownlint skips it: add `.impeccable/records/**` to the
  `ignores` of `.markdownlint-cli2.yaml`.

## OU-UR-01 (MUST) An exception is a record with an owner and an end

Tightens: none

An exception lives in `standards/urd/exceptions.yaml`, at the level that owns the rule (Ouroboric's:
[`exceptions.yaml`](exceptions.yaml)). It has these fields:

| Field | Meaning |
| --- | --- |
| `id` | the exception's ID, such as `EX-2026-001` |
| `rule` | the ID of the rule it excuses |
| `scope` | the repos it covers, or `"*"` for every repo |
| `what` | the deviation |
| `why` | the reason |
| `approved_by` | the person who approved it |
| `date` | the day it was approved |
| `expires` | the day it ends |

A check that finds a deviation passes only when an unexpired exception covers that repo and that rule. An
exception at a lower level can't excuse a rule from a higher one.
