---
title: One way in
status: accepted
date: 2026-12-15
related: [README.md, ../docs/1-company/charter.md, ../docs/1-company/design/2026-12-12-one-way-in-design.md]
style: spec
---

# One way in

The charter's eighth principle reads: "**One way in.** People, agents and the factory build, run, test and use
software through the same entry points, in the same environment. A tool may wrap them, never replace them."
This standard turns that principle into rules. The [design](../docs/1-company/design/2026-12-12-one-way-in-design.md)
gives the reasons. The area code is `WI`. Every repo in the tree obeys these rules, and so does every product
that a factory builds.

## OU-WI-01 (MUST) Every repo has a Makefile at its root with the shared targets

Tightens: none

The shared targets are `help`, `check`, `test` and `lint`. The file is named exactly `Makefile`. The command `make`
with no target MUST run `help`. A target with nothing to do in a repo MUST say so and exit 0. A repo MAY add
targets.

Check: `scripts/check-repos.sh --check make` reads the Makefile of each repo. It fails a repo with no `Makefile`.
It also fails a missing shared target, and a default goal that is not `help`.

## OU-WI-02 (MUST) Software that runs has one compose.yaml at its root, and the targets up, down, logs and ps

Tightens: none

Software that runs is a server, an app or a product with services. For a product, the root is its umbrella. The file
is named exactly `compose.yaml`. The target `make up` MUST build and start the software. The target `make down` MUST stop
it and keep its data. The targets `make logs` and `make ps` MUST show it. A library with nothing to run has no
`compose.yaml`.

The compose program is Docker Compose v2, at a version that Ouroboric pins. It is the same program on a
workstation, in CI and in the factory. A `compose.yaml` MUST use only features that work with that program against a
Docker engine and against a Podman machine's engine.

Check: `scripts/check-repos.sh --check compose` fails a repo that runs software and lacks `compose.yaml` or one of
the four targets. A repo runs software when it has a `compose.yaml`, when its `umbrella.yaml` has a `runtime:`
key, or when the script lists it as a repo that runs software. `scripts/ygg-smoke-starter.sh` renders the runtime
realm's files into a made-up product and starts them with `make up` on Docker and on Podman, when each engine is
there. It fails an engine where `make up` fails, the services do not get healthy, `/api/healthz` does not answer
through the web port, or `make down` does not keep the data.

## OU-WI-03 (MUST) CI calls the shared targets, and nothing else that checks

Tightens: none

A CI job MAY set up (check out, cache, log in). A setup step is a `uses:` step. Then the job runs `make <target>`.
A CI job MUST NOT run a check by its own command. Every `run:` step of a workflow MUST be `make` with targets.
It MUST hold nothing else: no `&&`, no `;`, no pipe, no second command and no extra line.

Check: `scripts/check-repos.sh --check ci` reads each workflow and fails a `run:` step that is not a `make` call.

## OU-WI-04 (MUST) A fresh clone needs only make, git and a compose engine

Tightens: none

The commands `make up` and `make check` MUST work on a fresh clone with nothing else installed. The shared targets
run in the pinned images of the repo, never on the host's own toolchain. A repo MAY offer host targets for speed,
under other names. CI and the factory MUST NOT use host targets. Tests that drive a container engine cannot run in a
pinned image, and `make check` MUST NOT run them. They have a further target, `make engine-check`. It runs on a
host with an engine, and in the CI jobs that have one.

Check (not built yet): a CI job on a fresh runner runs `make check`, and runs `make up` with a smoke test where
`OU-WI-02` applies.

## OU-WI-05 (MUST) Every image is pinned by digest, and each service version has one home

Tightens: none

Every image that a `compose.yaml` or a container file names MUST carry its digest. For a product, the image of a
service is the one that the runtime realm names, digest included. A product that needs another version records an
exception (`OU-UR-01`).

A CI job's own image (the `container: image:` of a workflow) in a repo of the Ouroboric organisation MUST be the
organisation's copy on `ghcr.io/ouroboric-dev/mirror/<name>`, pinned by the digest that `scripts/ci-images.json` lists
for it. Docker Hub refuses anonymous pulls from the shared addresses of the CI runners (`toomanyreq`), and the AWS
public registry limits the data it serves to them too, so the job never starts and a re-run does not help for long.
The copy has the same digest as the upstream image, so only the host and name in front of it change. The list is the one
home of the base-image pins for CI. `make mirror-images` copies each image of the list that the mirror lacks, by digest,
and never overwrites a tag; the workflow `mirror-images.yml` runs it on a change to the list and every week. A change of
a base image is two steps: the list first, then the CI files that use it, which `scripts/mirror-bump.py` prepares and opens as one
pull request per repo. A repo does not log in to Docker Hub to
get around a limit. A CI job that needs another image records an exception (`OU-UR-01`).

The image of a service in a `compose.yaml` SHOULD come from a registry that has no such limit. For Docker's official
images the recommended source is the AWS public registry, `public.ecr.aws/docker/library/<name>`. It serves the same
image at the same digest, so the pin stays the same: only the host in front of it changes. A repo outside the Ouroboric
organisation keeps that source for a CI job's image too.

Check: `scripts/check-repos.sh --check images` reads each repo's own local clone. It fails a repo whose workflow
(`.github/workflows/*.yml` or `*.yaml`) names a job `container:` image that is not a copy on the mirror at the digest
the list pins, or comes from Docker Hub (`docker.io/...`,
`index.docker.io/...`, `registry-1.docker.io/...`, or a name with no registry host such as `golang:1.26`), and prints
the file and line. It only notes, and does not fail, each Docker Hub image of a job's `services:`, of a
`uses: docker://` step and of the root `compose.yaml`, and each image it cannot read because it is an expression
(`${{ ... }}`, `${VAR}`). An `OU-WI-05` exception in Ouroboric's `standards/urd/exceptions.yaml` covers the repos in
its scope: one record covers every Docker Hub job image of such a repo, not one image. The check reads no other
exceptions file. It is not a default check and reports until every repo passes. Still to build: `scripts/check-repos.sh --check services` will read every
`compose.yaml` against the runtime realm's pack (today it compares three copies of the services' versions); for a
product outside Ouroboric's organisation, `check-standards` will check the rule, and Odin will check it when a
pointer moves. The runtime realm's service images (postgres and seaweedfs) are on `docker.io` today; moving them to
the AWS copy is a separate change in that realm, once the registry is checked to carry both digests.

## OU-WI-06 (MUST) make check runs every check the factory judges the repo by

Tightens: none

For a product leaf, `make check` runs every check that the pack of its realm lists for the leaf. The checks come
from the realm's checks image, which is pinned by digest. In a company's repo, the wiring is in
`.ouroboric/compose.checks.yaml`, because a company's repos name Ouroboric's tools only under `.ouroboric/`. For a
product's umbrella, `make check` runs the checks of each leaf. Then it runs the acceptance run. In that run, `make up` starts the product.
The acceptance specs and the contract probe run in a client container on its network.

A leaf checks itself. A leaf has no root `compose.yaml`. The services that its checks need are in its
`.ouroboric/compose.checks.yaml`, at the runtime realm's pins. A fresh clone of the leaf alone MUST pass
`make check`.

A check takes its context as an explicit input, never as a guess. Examples are the base commit (`BASE=`), a contract
file and a screens file. Outside a run, `BASE` is the base of the pull request in CI and `main` locally. A check
whose input is missing says so and passes with a note. The factory passes the same inputs that a person can pass.
For the same commit and the same inputs, `make check` and the
factory's ladder MUST give the same verdict.

Check (not built yet): a realm test compares the checks that the pack lists with the checks that `make check`
runs.

## OU-WI-07 (MUST) The factory starts software only through its compose.yaml and its shared targets

Tightens: none

The sandbox, the checks and the grader start the repo's own `compose.yaml` and call its shared targets. They MAY add
override files that isolate: networks, a firewall, mounts, limits and a client container. An override MUST NOT
replace the image, the command or the environment of a service.

One exception applies. Agents of the factory can edit files, and the factory MUST NOT use such a file to judge
that work. The `Makefile` and the `compose.yaml` of a product are product code, and a task MAY change them. The wiring of the
checks is not product code. The path `.ouroboric/**` is in the Hvergelmir baseline, so a change to it stops at
`guardrail-change`. The factory runs the checks from `.ouroboric/compose.checks.yaml` directly, not through
`make check`. `make check` MUST call the same file.

Check (not built yet): the tests of the sandbox and of the grader refuse an override that changes a service. A
standards check verifies that `make check` calls `.ouroboric/compose.checks.yaml`.

## OU-WI-08 (MUST) Local secrets are made, never committed

Tightens: none

`make up` MUST generate each key that the local run needs, such as the key pair of the store. It writes the key
to a file that git ignores. The repo commits an example file with placeholder values.

Check: the secret scan. `scripts/ygg-smoke-starter.sh` checks that git ignores `.env` and does not ignore
`.env.example` in a product made from the runtime realm's files.

## OU-WI-09 (SHOULD) A dev container at the root uses the same compose.yaml

Tightens: none

An editor that opens the repo SHOULD get the same services. The file `.devcontainer/devcontainer.json` names the
root `compose.yaml` and a work service.

Check (not built yet): the standards script reports a missing dev container as a warning.

## OU-WI-10 (MUST) Every test block can be run alone, through the same entry point

Tightens: none

A test block is a named, independent group of checks: a test file, a section of a shell suite, one Go test,
one Vitest file, one Playwright spec. While a change is built, its author — a person, an agent in the local
loop, or an agent in a factory session before it submits its attempt — runs the block the change touches,
again and again: test first, see it fail, write the code, see it pass. That cycle MUST NOT pay for the whole
suite. Asgard learnt this building `design-md`: every red/green cycle ran the whole tools shard (312 checks,
about 90 seconds, and its output in the agent's context); `SHARD=dm` runs the design-md block alone (146
checks in about 9 seconds), and the full run is unchanged
([asgard#68](https://github.com/ouroboric-dev/asgard/pull/68);
[journal, 2026-12-14](../docs/6-journal/2026-12-14-local-qwen4-loop.md)).

- Every block MUST be runnable alone, through the entry point OU-WI-01 already documents (`make test`,
  `go test`, `npm test`, `bash scripts/tests/<name>.test.sh`), with the runner's own filter where it has one:
  `go test -run '^TestName$' ./pkg/` (a slash names a subtest: `-run '^TestName$/Sub$'`), `vitest run <file> -t
  <name>`, `playwright test <file> -g <name>`, `pytest -k <name>`. A block with no filter of its own — a section
  of a shell suite — MUST be selectable by a name the suite itself defines (asgard's `SHARD=<section>`); the
  names MUST be written where that suite is documented, and the suite header MUST say how to run one block.
- The shared scaffold, fixtures and helpers a block needs MUST run for that block alone; unrelated setup MUST
  be skipped (`SHARD=dm` keeps the scaffold and the setup checks and skips the logo mass before the design-md
  block). Shared fixtures sit above the sections they serve, never inside one. Where a suite re-executes itself
  under a clean environment, as ouroboric's hermetic tests do (`scripts/tests/hermetic.sh`), the selection
  variable MUST pass through that re-execution, or the selection silently runs everything.
- A selection that matches nothing MUST fail, naming what was asked for. A run that ran no checks MUST never
  look like a pass.
- With no selection, the suite MUST run every check, exactly as before. CI and the factory ladder always judge
  the whole suite: a filtered run is the author's cycle, never the verdict, and `make check` keeps OU-WI-06's
  same-verdict rule. CI MAY split the whole suite into parallel shards only when their union is the whole
  suite and a gate job named `test` passes only when every shard did, as odin, midgard-react and asgard
  already do.
- A new block joins the repo's scheme in the commit that adds it. Package granularity alone is not enough when
  one package is slow: gleipnir's `sandbox` package takes about 240 seconds measured, one of its tests under a
  second; ouroboric's `ygg-proof-run.test.sh` takes about 113 seconds measured for 445 checks.

Check: `scripts/check-repos.sh --check blocks` reports, per repo, each shell suite (`scripts/tests/*.test.sh`)
over 300 lines with no `SHARD=`/`shard()` selector and each `AGENTS.md` (a realm template's included) that
documents `go test` but never `-run`. Reporting only, until every repo passes, as with `--check make`,
`--check compose` and `--check ci`. Pytest, Vitest and Playwright suites have native filters and are exempt.

## OU-WI-11 (MUST) Every umbrella has `make sync`, which brings its submodules to the latest main

Tightens: none

An umbrella pins each child at a commit, and a clone, a pull or a `git submodule update` leaves each child
detached at that pin, often behind its `main`. The work then starts on a stale base, a pull request carries a stale
pointer, or a factory run starts from a project that is not the tip. Every umbrella MUST therefore have the target
`make sync`, which is the one way to bring a working copy to the tip, recursively.

- The target MUST run `scripts/sync-submodules.sh`, and that file MUST be byte for byte Ouroboric's copy, so that
  every umbrella syncs the same way. A change to the script lands in Ouroboric first, and each umbrella takes the
  new copy.
- For each submodule, depth first, it MUST initialise one that is not checked out, fetch `origin/main`, and
  fast-forward the checkout to it: a branch `main` by fast-forward, a detached checkout onto a local `main` at
  `origin/main`.
- It MUST NOT lose work. A submodule with uncommitted changes, on a branch other than `main`, whose local `main`
  holds commits that `origin/main` lacks, detached at a commit that is not on `origin/main`, or with no
  `origin/main` MUST be skipped, with the reason, and the rest MUST still be synced. It never pushes, merges,
  resets or switches a branch away from work.
- It MUST print one line for each submodule and a summary, and exit 1 when it skipped any. `--dry-run` fetches and
  changes no checkout. It does not commit the umbrella's own pointers: `git status` shows them, and whether to
  commit them is a decision of the person or the plan.
- A repo with no submodules has no `sync`, and the check passes it.

Check: `scripts/check-repos.sh --check sync` reads the local clone of each repo. An umbrella is a name in
`UMBRELLAS` or any repo with a `.gitmodules`. It fails an umbrella with no `Makefile`, no target `sync`, no
`scripts/sync-submodules.sh`, or a script that is not Ouroboric's copy. Reporting only, until every umbrella passes,
as with `--check make` and `--check blocks`.
