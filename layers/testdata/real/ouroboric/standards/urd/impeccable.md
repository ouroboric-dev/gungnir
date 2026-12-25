---
title: Impeccable records and their context
status: accepted
date: 2026-12-13
related: [README.md, impeccable-brief.md, ../../docs/1-company/design/2026-12-12-impeccable-records-context-design.md]
style: spec
---

# Impeccable records and their context

A score means little without what was judged. This page says how a record of an Impeccable review keeps its
context, how two scores are compared, and how a judge stays blind to earlier results. The place of the records
and the gitignore block are in [the Urd README](README.md#impeccables-reports).

## When to run a blind judging

Impeccable's critique or audit run in the ordinary way is a working tool: use it as often as you like, and its
reports stay local. A **blind judging** is the slower run in a judging folder. It costs a fresh session and an
operator's time, so run it only when a score has to be believed or compared:

- a pull request changes a page that Impeccable reviews, and the pull request says the page got better (or
  claims it did not get worse): judge the build before and the build after, with the same fixture, states, scope
  and Impeccable version, so the comparison rule passes;
- the operator wants a baseline for a page that has no record, or for a new fixture, scope or Impeccable version;
- a record failed the comparison rule (`NOT COMPARABLE`) and the work still needs a before and after.

Do not run one for a change that does not touch what the judge sees, and do not compare two scores that the
comparison rule refuses: judge again with the missing fields matched.

Who does what: an agent makes the judging folder and records the result. A person runs `serve.sh` and starts the
judge's session, because the judge must be a fresh session in the personal setup, where Impeccable is installed,
and because the person decides when the report is done.

Before you start:

- the odin checkout you pass to `--odin` is a clean checkout, and `--tree` names the commit or tree to judge (for a
  newer build: `git fetch`, then `git switch --detach origin/main` in that checkout);
- the folder does not exist yet and is not under a scratchpad (the record tool refuses a `/tmp/claude-` path);
- the Impeccable skill answers `scripts/impeccable --version`, or you accept `impeccable: unknown`, which makes the
  record not comparable with any other.

When something goes wrong:

- The judge read earlier results, memory or another checkout: record it with `--judge-saw`, or `unknown` when
  nothing shows what it saw. Do not call the judge blind.
- The judge wrote the report outside `build/.impeccable/<kind>/`, or put an absolute path in it: the tool refuses
  the record (`REFUSED`). Ask the judge to move or fix the report. Do not edit a report by hand to pass the tool,
  unless you note the edit in `note`.
- The judging measured no pull request's work: drop the record. The record goes in the pull request of the work
  it measured, and a record with no such pull request has no home.

## The record and its sidecar

A record is a copy of one Impeccable report, in `.impeccable/records/<critique|audit>/`. Its sidecar sits next to
it: the record's file name plus `.context.yaml`, such as
`2026-12-12T17-43-55Z__internal-graphserve-page-page-html.md.context.yaml`. `scripts/impeccable-record.py` writes both or neither. It never rewrites either. A
correction is a hand edit in a reviewed pull request, with the reason in `note`.

```yaml
schema: impeccable.record-context/v1
build:
  tree: 74c21c9f0e...            # full 40-hex tree hash (required)
  commit: 017592a3b1...          # full 40-hex commit hash (optional)
subject:
  fixture: waiting-contract-gate/1
  fixture_source: 9f3c1d2e7a...  # full commit of the generator
  runs: [20261211-020655-265c40]
  states:
    waiting: {how: generated, since: 1d15h, last_visit: at-plan-gate}
scope: graph-editor-returning-operator/1
impeccable: 4.13.8
judge_saw: [none]
compares_with: [2026-12-12T18-14-53Z__internal-graphserve-page-page-html.md]
note: One or two sentences.
```

| Field | Meaning |
| --- | --- |
| `schema` | always `impeccable.record-context/v1` |
| `build.tree` | the judged tree, as a full 40-hex hash. Required. It may not be `unknown` |
| `build.commit` | the judged commit, as a full 40-hex hash, when the build was a commit |
| `subject.fixture` | the fixture's id and version, as `<id>/<version>`. Absent when a live run was judged |
| `subject.fixture_source` | the full commit of the generator that wrote the fixture |
| `subject.runs` | the runs the judge opened |
| `subject.states.<name>.how` | how the state reached the page: `generated`, `faked-in-browser` or `live` |
| `subject.states.<name>.since` | the time from the run's last event to generation. Set for a generated state |
| `subject.states.<name>.last_visit` | the last visit the judge's browser was given, by name |
| `scope` | the scope's id and version, or the scope words of an old record |
| `impeccable` | the Impeccable version that judged |
| `judge_saw` | `[none]`, or a list drawn from `memory`, `earlier-report` and `unknown` |
| `compares_with` | earlier records of the same kind, by file name |
| `note` | what the judge could not reach, or why a comparison is partial |

Rules for the fields:

- The build is a tree, because a squash or a reword keeps the tree. A build that is not a committed tree is not
  judged. A short hash is refused.
- Any field except `schema` and `build.tree` may be `unknown`. An `unknown` field fails any comparison it is part of.
- `judge_saw: [none]` means the judge ran in a judging folder from the fixed brief. Anything else comes from what
  the operator knows. When nothing shows it, write `[unknown]`. Never guess.
- A record names only earlier records in `compares_with`, because a sidecar is not rewritten.
- A sidecar holds no session id, no `claude.ai` link, no scratchpad path, no `Claude-Session` trailer and no
  operator name. The tool refuses it (`REFUSED`).

## The judged build stays fetchable

A squash merge leaves a branch's commits on no ref, so a fresh clone loses them. When a record is made, the bot
pushes the tag `judged/<first 12 hex of build.tree>` on the judged commit. These tags are not release tags.

The tool prints the command as a `TAG` line and never pushes. `--check` verifies that the sidecar's tree is its
commit's tree (`TREE MISMATCH`) and that the tag exists (`UNTAGGED`). It checks neither when the commit does not
resolve, as in a fresh clone.

## The comparison rule

Two scores compare only when what they measured is the same. The check reads the sidecar of a record that names
another in `compares_with`. These fields must be equal:

| Field | Why |
| --- | --- |
| the kind (the folder) | a critique and an audit score different things |
| `subject.fixture`, `subject.runs` | different runs show different pages |
| `subject.states`: names, `how` | a faked state is not the same page as a generated one |
| each state's `since` | a gate that waited a minute reads differently from one that waited a day |
| each state's `last_visit` | the page shows what changed since the operator's last look |
| `subject.fixture_source` | another generator may write another run |
| `scope` | the scope steers what the judge looks at |
| `impeccable` | a new version may score differently |

A field absent on both sides is equal. A field that is `unknown` on either side fails. `build` and `judge_saw` are
not compared: the build is what a comparison measures, and two judges that saw the past can still be compared. The
index marks them.

A failure prints one line per field, with both values. `--check` prints
`NOT COMPARABLE <kind>/<a> -> <kind>/<b>: <field> differ (<a's value> vs <b's value>)`, one line for each field of
each `compares_with` pair. `scripts/compare-critiques.py` and `scripts/compare-audits.py` print
`NOT COMPARABLE: <fields>`, and with `--anyway` they print `WARNING: not comparable: <fields>` and compare all the same.

## The index

`.impeccable/records/README.md` holds one row per record: date, kind, score, build, subject, states, what the
judge saw, and the record compared with. It is generated and never edited by hand. The tool rewrites it each time
it records something. `--index` rewrites it alone. `--check` reports `STALE INDEX` when the file differs from what
the tool would write. A record whose judge saw anything other than `none` is marked.

## Fixtures and states

The fixtures, the generator and the scopes are in odin: `testdata/impeccable/` and `cmd/impeccable-fixture`. The
judging script, `scripts/impeccable-judging.sh`, and the `serve.sh` it writes are in this tree.

A fixture is a frozen run that a generator writes, so a judge opens the same page every time. Its name is
`<id>/<version>`. A merged version never changes, and neither does its golden digest. Every time in a fixture is
UTC and derived from durations. "Now" is the moment the generator runs.

A state is the base run plus the events that lead to it, written by the same generator, so the browser fakes
nothing. The state names are a shared list. The first fixture, `waiting-contract-gate/1`, has `waiting`,
`moved-on-gate` and `stalled-2h`. Each state also fixes a last visit, because the page keeps "since your last
visit" in the browser's localStorage under the key `ygg-graph-seen:<run id>`, and writes that key itself when the
page is hidden. The brief tells the judge to set the value from the state's origin (`http://127.0.0.1:<port>/`) in
the tab that loads the URL, again before every load.

## The judging folder and the brief

The judging script, `scripts/impeccable-judging.sh`, makes a fresh folder outside every project folder. Its header
gives the flags:

```text
<dir>/
  build/             the stated tree, with every .impeccable/ removed except the top one's design.json and
                     critique/ignore.md; a tree that holds a symlink is refused
  bin/               ygg, built from build/, and the fixture generator
  fixtures/          odin's testdata/impeccable/, from --fixture-from
  serve.sh           generates one fixture per state, then serves each
  brief.md           the brief, filled in
  brief.template.md  the same brief, from which serve.sh writes brief.md again
  judging.yaml       what the sidecar will say
```

The operator runs `../serve.sh` from `<dir>/build`. It generates each state's fixture into `<dir>/fixture/<state>/`,
so "now" is when serving starts. It holds the run of `stalled-2h`, serves each state with `ygg graph` on ports 8901
upward, and writes each URL, origin and visit into `brief.md`. One `serve.sh` at a time serves a folder. Leave it
running. In a second terminal, the operator goes to `<dir>/build`, starts a fresh session, tells it to read
`../brief.md` and follow it. Press Ctrl-C in the first terminal only after the report is written: it stops every
server and hold. The brief calls `<dir>` the judging folder. The folder is new, so the session holds no project
memory. The report lands in `<dir>/build/.impeccable/<kind>/`.

The script asks the Impeccable skill for its version. When no skill answers, it refuses unless the operator gives
`--impeccable-unknown`: a record made from that folder says `impeccable: unknown` and is not comparable with any
other.

The brief is [`impeccable-brief.md`](impeccable-brief.md), a template with a version. The script fills in the
kind, the scope, the build, the states and the fixture. The scope is a file in odin,
`testdata/impeccable/scopes/<id>/<version>.md`. `judging.yaml` holds the sidecar's
fields, plus `kind` and `brief` (the brief's version), which the sidecar does not keep.

## How to record

1. Make the judging folder with `scripts/impeccable-judging.sh`, run its `serve.sh`, and judge in it, from the
   brief.
2. Record from the folder, in the repo of the work it measured:
   `python3 -I scripts/impeccable-record.py --judging <dir> [--compares-with RECORD] [--note TEXT] <repo>`.
   A flag overrides a field of `judging.yaml`, such as `--judge-saw memory` when the brief was not followed.
   Without `--judging`, give the context by flags: `--tree` or `--commit`, `--fixture`, `--fixture-source`,
   `--runs`, `--state NAME=HOW[,since=D][,last_visit=V]` (repeatable), `--scope`, `--impeccable`, `--judge-saw`.
   With flags and more than one new report, name one with `--report NAME`.
3. Run the command on the `TAG judged/<tree12> ...` line the tool printed, in the checkout of the repo. It makes the
   tag here and pushes it with `scripts/as-bot.sh`, which is ouroboric's own script, not a copy in that repo
   (give its path if the repo has none). `--check` reads the local tag.
4. Commit the record, its sidecar and the index in the pull request of the work the review measured.
5. `python3 -I scripts/impeccable-record.py --check <repo>` must pass. A record made before this standard gets
   its sidecar with `--context-for RECORD`.

Status words the tool prints: `recorded`, `kept`, `REFUSED`, `MISSING`, `NO CONTEXT`, `BAD CONTEXT`,
`NOT COMPARABLE`, `STALE INDEX`, `UNTAGGED`, `TREE MISMATCH` and `TAG`.

## OU-UR-02 (MUST) An Impeccable record has a context sidecar

Tightens: none

Every record in `.impeccable/records/` MUST have a valid `<record>.context.yaml` next to it, written with the
record. The tool MUST NOT write a record without one, and MUST NOT rewrite a record or a sidecar. A sidecar MUST
name the judged tree as a full hash, and the judged commit MUST carry the tag `judged/<tree12>` once the commit
resolves. A sidecar MUST NOT hold a session id, a `claude.ai` link, a scratchpad path or an operator's name.
`impeccable-record.py --check` MUST pass.

## OU-UR-03 (MUST) An Impeccable judge is blind to earlier results

Tightens: none

A judge MUST work in a judging folder from the fixed brief, and MUST NOT read project memory, `.impeccable/`
history, an earlier report or another checkout. The assessors set the scores. When the judge saw anything else,
the sidecar's `judge_saw` MUST say so. When nothing shows what the judge saw, `judge_saw` MUST be `[unknown]`.

## OU-UR-04 (MUST) Two Impeccable scores are compared only when the comparison check passes

Tightens: none

A comparison of two records MUST pass the comparison rule above. `scripts/compare-critiques.py` and
`scripts/compare-audits.py` MUST stop and print `NOT COMPARABLE` when it fails. `--anyway` prints the comparison
under a warning that names the differing fields, and the report MUST keep that warning. A judge MUST NOT run the
compare scripts.
