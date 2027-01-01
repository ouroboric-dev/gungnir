---
title: Gungnir architecture
status: draft
date: 2026-10-12
related: [https://github.com/ouroboric-dev/yggdrasil/blob/main/docs/2-engineering/specs/2026-10-11-yggdrasil-v0-spec.md]
style: reference
---

# Gungnir architecture

The contract: Go interface types and JSON schemas for ledger events, `graph.yaml`, `pack.yaml` and `factory.yaml`.

## Responsibilities

- Defines every interface the components share: `Agent`, `Sandbox`, `StateStore`, `Remote` and
  `Tracker` (spec §2.2).
- Defines the schemas: `factory.yaml`, `graph.yaml`, `pack.yaml`, ledger events (with OpenTelemetry
  `gen_ai.*` field names) and findings.
- Defines what a realm and a project say about each other (change realm-leaf-naming): a project's `umbrella.yaml` pins
  its graph (`graph` and `graph_version`, both or neither, such as `software` at `0.1.0`), its runtime (`runtime` and
  `runtime_version`, both or neither, such as `niflheim-local` at `0.1.0`; `leaves.yaml` carries the same pin as a
  `runtime` block with `realm` and `realm_version`) and, for each leaf, the realm that provides it and the leaves it
  consumes. A top-level `realm` or `realm_version` is refused with the way to pin a graph. A build realm's `pack.yaml`
  offers a leaf recipe (template, implementer prompt, checks), declares the services its leaves `needs` (an older
  pack names `services` itself), and
  may have no graph; `leaves.yaml` is the spec stage's list of a product's
  leaves and their realms.
- Says what a build realm needs and what a runtime realm provides (change gallery-runtime): `pack.yaml`'s
  `needs` lists the services its leaves need (`gungnir.Needs`: `postgres`, a Postgres-compatible database, and
  `s3`, an S3 API; each named once), and `provides` maps each need a runtime realm meets to one of its
  `services` of the same name (`Pack.Provider(need)`). A pack with a `leaf` and `provides` or `product` is refused: a
  runtime realm provides no leaf (and, with a `sandbox`, no stack). A runtime realm's `product.start` is a regular file of the
  pack that Odin's init copies to the project root as `start.sh`.
- Defines the parts of a process library (change process-library, slice 1): `library.yaml` (`ParseLibrary`: a `name` and the
  `levels` it holds, of `steps`, `loops`, `graphs`, each once), a reference `<library>/<part>` (`ParseRef`; a part name holds no
  `--`), a step (`step.yaml`, `ParseStep`: an agent node without its id and repo) and a loop (`loop.yaml`, `ParseLoop`: an
  implementer, `leaf` or a step, run against reviewers, with no field for the check ladder). Their `params` (`Param`, with
  `Value` to normalise a value) name the few fields a use may set; a parameter that sets a guardrail (`gate`, `checks`,
  `realm`, `input`, `output`, `prompt`, `scratch`, `read_only`, `when`, and the rest of spec §3.5's list) is refused at parse, and
  so is a field both written and set by a parameter. `HashTree(fsys, dir)` hashes a part's folder in the format of Odin's realm
  hash.
- Defines a graph part (change process-library, spec §3.4): `graphs/<name>/graph.yaml` with `schema: 3` (`ParseGraphPart`,
  `graph-part.schema.json`), which states the realms it `serves`, its `design_input`, the `inputs` and `outputs` of an included
  graph and its `params`. A node is an inline node, exactly a schema-2 node of its kind and place, or a use (`step:`, `loop:` or
  `graph:` with a reference, an `id`, `with` and `bind`, and a step's `reviews` and `repo`, a loop's `repo`); any other key on a
  use is refused, naming it. A foreach or fanout body may hold uses. No id or part name holds `--`, which is reserved for
  includes. A graph parameter `sets` a path of node ids, then a field of spec §3.5's graph list, a use's `step`, `loop` or
  `graph`, or a parameter of the used part; the never-list is refused at parse. What needs the used parts is the resolver's.
  Its `roles` say which agent and model a role has, as a graph pack's do.
- Says which runs need a design input (change product-ui-from-design-system): a graph pack's `design_input: true`
  (refused on a pack with no graph), and a build realm's `leaf.ui: true` for a leaf with a user interface.
- Gives a graph a schema version: `graph.yaml` states `schema: 2` (required, an integer; 2 is what
  `schema.GraphSchema` reads now), and a Gungnir refuses a graph that needs a higher one. It refuses schema 1 too, which
  declares no node's input and output (change typed-boundaries). `factory.yaml` names the
  store of graph packs with `graphs:` (`dir`, a clean absolute path, as `realms:` is). A graph pack is a
  `pack.yaml` with a `graph`; `HoldsRecipe` (of `Pack`) says whether it also holds a recipe (`checks`, `leaf`,
  `leaves`, `sandbox` or `services`), and only such a pack serves the leaves that pin no realm. No `pack.yaml` says which
  agent or model a role has: a graph does (change model-endpoints).
- Lets a graph say which agent and model a role has (change model-endpoints): `roles` maps a role to a `Choice`, with
  an `agent`, a `model` by its common name and maybe an effort, `reasoning`. A role that no step has, with the graph's
  own parameters or in this run, is refused, and so is a model's name with a `/`. A reader finds the choice at each
  step, never by the role's name: `Node.Choice` and `Reviewer.Choice` (`Chosen`: the choice, and in `Graph` the graph
  that made it), nil where no graph chose, so `factory.yaml` answers. `ParseGraph` puts it there from `roles`, and
  refuses the key `choice` in a graph that a person wrote. `ParseRunGraph` is for the graph that a run keeps, a graph
  pack's copy or a resolved one: it takes the key, but not beside `roles`, and holds its model to the same form.
- Defines the graph's nodes beyond the loop: `foreach` (a task shape repeated for every ready task, in the
  leaf and the realm of the task), scratch agents, `publish`, `tasks` and `init`, and `back_to` for a
  refusal that goes back into an earlier node.
  A `merge` or `pointer` node may set `recheck` (change checks-run-once, CO-T05): `always`, the default, runs
  its checks again; `changed` lets Odin keep the checks that passed on the same commit with the same inputs.
  `Node.Rechecks()` reads it, `always` when unset.
  An `init` node MAY have `creates: true` (`Node.Creates`): it creates the repositories that the leaves file names and the project
  lacks. Only a graph that builds new software says so. Without the key the node creates none, and Odin refuses such a leaves file. No parameter sets it,
  and every other kind refuses the key.
  A `fanout` may set `attempts` (1 to 10, `DefaultAttempts` when unset): the tries for one item within one run of
  the node. A `publish` may take a `fanout` as `from` only when the fanout assembles `ygg.ui/v1`.
  A `fanout` may review each item (change ui-design-quality, UI-Q09): its body may hold a second node after the item's
  node, a scratch agent whose output is `ygg.ui-review/v1` (`Node.ReviewNode`), and `reviews` (0 to `MaxReviews`, 5)
  says how many times one item is reviewed at most: `DefaultReviews`, 2, when the body holds a review node and the key
  is unset, and 0 switches the review off. `ParseGraph` keeps the number in `Node.ReviewRounds`, since `Node.Reviews` is
  an agent's `reviews`, a node id. The graph check refuses a body of three nodes, a review node that is not a scratch
  agent, is not the last node or outputs another contract, a review node that sets `reviews`, a `reviews` that is not a
  whole number from 0 to 5, and a `reviews` above 0 with no review node. `CheckTypes` refuses a review node that does
  not declare the item's node in its input, and an item's node, in a body with a review node, that does not declare
  `rejection`.
- Reads a plan's `tasks.md` exactly into `Feature`s, applies the Definition of Ready (`CheckReady`),
  and defines `features.json`, which Odin alone writes. Given a run's binding contract (`WithContract`, change
  binding-contract-and-scenarios), readiness also refuses an operation no task builds or two build, an id the contract
  lacks, and `operations` on a task outside the leaf that owns the contract; the template's health route counts as
  built. Given the run's scenarios and web leaf (`WithScenarios`, CS-T10), it refuses a scenario no task names, a
  task's `scenarios` id that is not a scenario, a `@browser` scenario no task of the web leaf names, and a scenario
  whose last naming task, in build order, comes before a task that builds an operation it calls; with `WithContract`
  too, a scenario that calls an operation the binding contract lacks.
- Describes a sandbox (`SandboxSpec`): the leaf or scratch folder it holds, the stack layer of the
  leaf's realm, and the services it starts beside the work container (each with an optional command, for
  an image that does nothing without one). A leaf's sandbox may be read-only (`ReadOnly`): a loop's reviewer
  reads the leaf in a sandbox of its own (change reviewers-side-by-side); a scratch folder never is.
- Says what a realm's stack is (change realm-content): an image pinned by digest, or a build context in
  the realm, whose files (and the stage built, its `target`) are hashed into the local tag of the image `ygg sandbox build` builds from it.
  A realm may name a second stack for the acceptance checks that run on a snapshot of the whole project.
- Defines the design-conformance review (spec §4.2): a scratch reviewer (`reviews`) reads another scratch
  agent's output, its verdict (`Conformance`) is read exactly, and the spec gate reads it (`deviation_from`).
- Defines the grader's contract (spec §11): the `grade` node, which is the last node of a graph and has no
  other field; the `grader:` block of `factory.yaml` (`tasks_dir`, `suite_dir`, `timeout`, `memory`,
  `cpus`: all five are set, none has a default, the two folders are separate and `memory: none` with
  `cpus: 0` is the written choice of no limit); `score.json` (`ygg.score/v1`: the reward, the fail-to-pass
  and pass-to-pass tallies, the categories and their weights) and a suite's `manifest.json`
  (`ygg.suite/v1`). A score that does not add up and a manifest that can be read two ways are refused.
- Defines the ledger events of grading (`grade_started`, `grade_finished`, `grade_refused`), of routing
  (`routing_index_built`, `pointer_contract_checked`) and of dependency checks (`deps_checked`,
  `deps_bump`). A reward of 0 is still written. A refusal has one reason: `retired`, `missing_suite`,
  `brief_changed`, `bad_manifest` or `bad_task`.
- Defines `Usage.BilledUSD`, the part of a session's cost that a paid API bills. The dollar caps count it, and not the
  cost figure of a subscription's sessions, which is what they would cost on the API and which nobody charges.
  `Usage.CostFromGateway` says that a cost was made from what the gateway reported; the engine sets it, a sum keeps it
  when each part with tokens has it, and neither the ledger nor the run view holds it.
  `Usage.BilledEstimated` marks the billed part alone: what a provider reported is no estimate because of another cost
  beside it. A usage writes the key only when it is so, and Odin keeps it out of the spend journal, which an older ygg
  reads strictly. An adapter that knows no cost leaves the cost 0. The caps count dollars, and need a `usd`, when an endpoint of `factory.yaml` is paid and serves a
  model (`Factory.PaysPerToken`), whatever a role's agent or model is called. The schema never names an adapter: it asks
  `schema.Adapters` (`Known`, `Names`, `SandboxOnly`, `CheckOptions`), which `agent.Registry` implements.
  `schema/schematest` holds a stand-in for tests.
- Describes the agent adapters: package `agent` holds `Spec` and `Registry`, the list of specs. A spec says which
  protocol the adapter speaks (`API`), which program it runs (`Program`), whether it runs only in a sandbox, the JSON
  schema of its `options:`, whether it reads images at a place, its remarks on a place for the table of steps
  (`Remarks`) and its warnings on the machine for `ygg doctor` (`Doctor`). It names no host and says nothing of money.
  The adapters live in gleipnir.
- Says what an adapter is made from (`Spec.New`): `Settings` (inactivity and options), one `Place` and `Env`. A place is
  the kind of the endpoint (`KindOf`: `claude`, `openrouter` or `own`, never the operator's name for it), its own name
  for the model, `Context`, `Output`, `Images`, the listed `Efforts` and the `Effort` to send, where `off` is sent as
  `none` and an empty one is not sent. An adapter with no `API`, such as `scripted`, needs no place (`Spec.NeedsPlace`);
  every other one reaches its endpoint through a gateway. `New` starts nothing, so its error refuses a run before it
  starts. `Spec.Make` is what the engine calls: it refuses a place that is not whole (an unknown kind, no model, an
  effort that is not listed or not chosen), a place for an adapter that needs none, and a program with no protocol, then
  calls `New`.
- Defines the model list of the local models: `models.schema.json`, `ParseModels` (the schema, then the checks it cannot make:
  one DNS label for the server name, a port that is not 8080, clean absolute folders, plain `args` keys and values) and
  `Preset`, which writes llama-server's preset INI.
- `SandboxSpec.Gateways` (a list of `Gateway`: network, name, port; change model-endpoints) names the gateways through
  which the sandbox's sessions reach their models, one for each endpoint. A sandbox names no model server. `Validate`
  holds each to one DNS label that starts with a letter, a plain network name and a port. It refuses the names `work`,
  `fw` and `localhost`, two networks, two gateways with one name, and a service with the name of a gateway: the firewall opens a
  name's ports on every address the name has.
- Defines `Tracker`, and the `Board`, `Card` and `Column` it returns: six columns in reading order, a board that is
  checked (no unknown column, no task twice, a blocked card says why).
- Defines the tracker work item (`TrackerItem`, `tracker-item.schema.json`, `ygg.tracker-item/v1`) and its revision
  (`TrackerRevision`: `sha256:` and the hex SHA-256 of the title, one NUL byte and the body). Defines the tracker adapter
  protocol (`TrackerRequest`, `TrackerTarget`, `TrackerAnswer`, `TrackerError`, `tracker-protocol.schema.json`, `ygg.tracker-protocol/v1`),
  version 1 (`TrackerProtocolVersion`) and version 2 (`TrackerProtocolVersionSettings`), with the six operations describe, get, list, add, update and delete, and the nine
  error kinds not_found, credential_refused, rate_limited, unreachable, unsupported, moved, invalid, unknown_state and
  transition_refused. Every request may
  carry an optional `target` (`TrackerTarget`): the optional `scope` (the board, repository or path in the tracker) and
  `url` (the tracker's URL), as the operator's config names them, and nothing else; a credential is never part of a
  request. Every request may carry an optional `mapped_states` (`TrackerRequest.MappedStates`), every state word of every stage of the project's stage map, each once, non-empty when present; it tells an adapter which words are states and never which stage a word belongs to, since ygg alone applies the map. An adapter ignores a request field it does not know, and the request definitions of `tracker-protocol.schema.json` accept a field they do not name, while the answer definitions refuse one. A future request field that must not be ignored needs a new protocol version. Version 2 is that for `settings`: it is version 1 with `target.settings`, a map of text values (names match `^[a-z][a-z0-9_]*$`; a value is one line with no control character, and more than spaces), in the request, and three fields in the answer. `describe` is asked and answered in version 1 alone. An answer carries the version of its request, or version 1 when the adapter does not speak it. An adapter that speaks version 2 refuses, with `invalid`, a setting it does not know and a value it does not take. A setting is never a credential. ygg reads one setting too, `run` (`TrackerSettingRun`), whose value `container` (`TrackerRunContainer`) says that the adapter starts containers, so ygg hands it the engine. The three fields are news about the adapter's own copy of the tracker, one line of text each, with no control character and more than spaces: `not_sent` (`TrackerAnswer.NotSent`), on every answer, an error too, says that a change is made in the copy and not sent, and why; `stale` (`Stale`), on a `get` or a `list` with no error, why a wanted pull did not happen; `as_of` (`AsOf`), on the same answers, the time of the last pull (RFC 3339, UTC) when the answer is from the copy. A successful `list` answer may carry an optional `left_out` (`TrackerAnswer.LeftOut`), a whole number of 0 or more: the number of items the adapter holds and could not give. No other answer takes it, a failed answer included, and the Go type leaves it out when it is 0. An item on the wire (`TrackerWireItem`) has no stage. Defines the stage map (`TrackerStages`, `tracker-stages.schema.json`,
  `ygg.tracker-stages/v1`) with `Check`, `State` and `Apply`; a state the map does not name is an error
  (`ErrTrackerUnknownState`). `ValidateTrackerItem`, `ValidateTrackerRequest`, `ValidateTrackerAnswer` and
  `ValidateTrackerStages` check the schemas. These are not the agent adapters of `schema.Adapters` and package `agent`.
- Holds the tracker adapter suite, package `trackertest` (not the design-conformance review of `ygg.conformance/v1`).
  It runs an adapter program once for each request through the tracker protocol, with the credential in
  `YGG_TRACKER_TOKEN` (`TokenEnv`, which takes its value from `gungnir.TrackerTokenEnv`), and ends it after 60 seconds or a shorter `Config.Timeout`. The adapter's author
  implements `Setup` (`Seed`, `Inspect`, `Fault`, `Cleanup`; all but `Seed` may answer `ErrUnsupported`) and calls `Run`
  from a `go test`; `Check` returns the `Report`. The cases are describe, required-fields, list-pages, write-refused,
  update-moved, update-once, update-edit, add-once, delete, errors/not_found, errors/credential_refused,
  errors/rate_limited, errors/unreachable, errors/unknown_state, errors/transition_refused, credential-redirect,
  hostile-body, read-after-write, unmapped-label, version-refused, settings-refused, not-sent, stale-read,
  credential-not-in-output and abilities. Every request the suite sends carries `mapped_states`: each state word the setup returned in `Seeded.States` during the run, once; the describe case seeds one item of each stage. A setup may also implement `LabelSetup` (`Label`, which may answer `ErrUnsupported`) to put a word that is not a state on an item; without it, `unmapped-label` is `Skipped`. The suite sends version 2, with the settings, on every request but `describe` when the target given (`Seeded.Target`, `FaultPlan.Target`) holds settings, and version 1 otherwise; with settings, the describe case also wants version 2 in the list. `version-refused` sends an update of version 2 to an adapter that does not list 2, and of a version it does not list to one that does, and wants `invalid` and nothing changed; a setup that cannot inspect is asked with a `get` before and after, and where a `get` cannot show the change (a comment) the case is `Skipped`, saying that only `invalid` was checked. `settings-refused` wants `invalid` for a get and an update with settings the adapter does not take, and nothing changed; a setup names them through the optional `SettingsSetup` (`BadSettings`). `not-sent` provokes `FaultNotSent` and wants the change made, and `not_sent` on the update and on a get after it; it needs `Inspect`. `stale-read` provokes `FaultStale` and wants the item and `stale` from a get. The last three are `Skipped` with a setup that cannot provoke them. `Inspect` returns an item's state, comments,
  title and body, and `Fault` can also provoke a refused transition (`FaultTransitionRefused`). A
  case ends `Passed`, `Failed` with its reason, or `Skipped` with its reason, and never `Passed` when the setup cannot
  provoke it. An answer that is missing, does not parse or does not match the protocol fails its case.
- Says where a project's tracker settings live. A project's `umbrella.yaml` may hold an optional `tracker` block
  (`UmbrellaTracker`): `type`, any non-empty word; `stages`, the stage map, checked with `TrackerStages.Check`; and
  `moves`, false when left out. The operator's `factory.yaml` may hold an optional `trackers` list (`FactoryTracker`),
  one entry for each project by the exact text of `project`, with `kind` (only `command`), `command`, and the optional
  `scope`, `url` and `token_env`, the name of the environment variable that holds the credential, never its value.
  In place of `token_env` an entry may hold `token` (`CredentialSource`), a map with the one key `command`: a program
  and its arguments, run with no shell, that gives the credential; an entry that has both is refused.
  `Factory.NamesCredentialCommand` says whether the config names a command here or at an endpoint. Gungnir runs no
  command. `TrackerTokenEnv` is `YGG_TRACKER_TOKEN`.
- Says where models are served (change model-endpoints): `endpoints` of `factory.yaml` (`Factory.Endpoints`, `Endpoint`)
  maps a name to `url`, `api`, `credential` (a `command` or the name of a variable, `env`), `paid`, `private` and
  `inactivity`. `ParseFactory` fills in what an entry leaves out: `api` is `openai`, `paid` is true. One table holds the
  two endpoints that ygg knows, `claude` and `openrouter` (`KnownEndpoint`): `url`, `api`, `paid` and `private` are
  refused on them, and so is an own endpoint at the host of one, whatever its port, path or letter case. An own endpoint
  needs a `url`, and speaks `openai`. Its address is taken only in a form that every program reads in the same way (no
  user, query, fragment or escape, no dot after the name, an IP address in full) and is kept in one form. A
  credential goes over `https`, or to this machine (`Endpoint.OnThisMachine`: `localhost` or `127.0.0.1`). No refusal
  shows a `url`, a command, an unknown key inside a credential, a value of `inactivity`, or what stands in `env` and is no
  variable's name. A key that has no form of ours, or that holds an `@`, is not shown either. The same holds for a
  tracker's `token_env`, for a key of a tracker or of its `token`, and for a wrong name of an endpoint of more than 20
  characters, in `serve` and a run file too. The message names the place and says why the value is not there.
- Holds the facts of a model at an endpoint (`Endpoint.Models`, `EndpointModel`), by its common name, which has no `/`:
  `as` (the endpoint's own name, else the common one), `context`, `output`, `images`, `efforts` and `price`. `context`
  and `output` are needed. A model of a paid endpoint needs a `price` with input and output above 0. A price for cached
  tokens that is left out reads as the input price, and one that is written as 0 stays 0. `claude` takes no `models`.
  `EndpointModel.Effort` gives the word that a role's sessions send: the role's, else the highest of `efforts`, else
  `off`, and none when the model lists none. A word that is not listed is refused.
- Says who serves a run (change model-endpoints): a run file (`ParseRunFile`, `run-file.schema.json`), which `ygg run --serve`
  takes, holds `default`, a list of endpoints, and `steps`, the endpoint of a step by its name, or one of the two. `serve` in
  `factory.yaml` (`Factory.Serve`) is the operator's standing choice and holds `default` alone. An endpoint that `endpoints`
  does not have is refused by name, a known one too (`Serve.Check`, also for names that no file gave). A step's
  name that no graph can have is refused too. Whether the graph has a step, and what an endpoint can serve, is Odin's.
- Holds what the operator puts in place of a graph's choice (`Factory.Replace`): `replace.<graph>.<role>` is a `Choice`, with an
  `agent` that the adapters know, a `model` by its common name and maybe an effort, `reasoning`. The graph is the one that is
  run, `<library>/<graph>` or a graph pack's name. An agent that runs only in a sandbox needs the `sandbox` section, as a
  role's does. A pack and a graph hold no `endpoints`, `serve` or `replace`.
- Refuses a `factory.yaml` from before endpoints, with the lines that take the place of each old key and none of its
  values: the blocks `credentials` and `models`, a role's `price` and `images`, and a role's `model` that holds a place
  (a `/`), such as `openrouter/…` or `local/…`. `ParseFactoryOfOldRun` is for a command that only reads or cleans a run:
  it takes such a config too and drops the old blocks, so no command of `credentials` comes out of it.
- Defines the ledger fields that `ygg view metrics` reads: the event `dispute_ignored`, `ygg.finding.origin` (`check` or
  `review`) on every finding line, the bench numbers of a measured routing index (`ygg.routing.bench`,
  `ygg.routing.baseline`, `ygg.routing.threshold`, each from 0 to 1 and written when 0) and the build of ygg that wrote a
  run (`ygg.factory.version`, on `run_started` and `run_resumed`).
- Defines the ledger fields of a session's place (change model-endpoints): `ygg.endpoint.name`, `ygg.endpoint.model`
  (the endpoint's own name for the model) and `ygg.endpoint.paid` (written when false too), all three or none. With
  them, `gen_ai.request.model` is the model's common name. An older line and a scripted session have none.
  `StepChoice` is the same for a step, with its agent, model and effort: `steps` of the run view and of the run record,
  and `steps` of a pack in the graph store, by the step's name and beside the roles. An address is refused in all of
  them, and as `as` in `factory.yaml`, by one definition (`no_address` in `run-record.schema.json`), so that the ledger
  takes each name that a config gives: a value with `://`, or one that starts with `localhost`, an IP address or a host
  with a dot, and then a port of two to five digits, also after `name@`. After `name:password@` a host needs no port, so
  that no password gets there. `mistral:2409`, `amazon.nova-pro-v1:0`, `model@q4_k_m` and `model.gguf` are names.
- Defines the event `small_request` (change model-endpoints): a small request that came before the first session of a run,
  one line for each agent, model, place and effort that was asked, with what all its tries used. It names the agent, the
  model and the place, `ygg.effort`, which no other line has, and in `ygg.result` how it ended: `passed`, the status that
  it failed with, or one of `signed_reasoning`, `refused`, `no_answer`, `not_whole`, `error` and `given_up` (another
  request failed first, or the run was interrupted). The schema lists the keys that it may have, so a server's words
  cannot get there. `small_requests` of the run record is their sum, a part of its `usage` and of no role.
- Defines the kinds of a failure in a check's result (`ygg.check/v1`, `CheckFailure.Kind`): `test`, `lint`, `type`,
  `build`, `scan`, `policy`, `service` and `other`. `service` (`FailureService`, change review-loop) is a service
  that the sandbox gives the check and that did not answer. `CheckResult.ServiceUnavailable()` says that a check
  failed with only failures of that kind: such a check judged nothing, so the loop raises no finding from it and
  uses no attempt (spec §9.5). The converter that writes the results, `ygg-check-result` in `gleipnir`, holds the
  same list.
- Defines the `routing` block of a graph pack's `pack.yaml` (`threshold`, and `bench`, the bench file from
  the project root): the share of bench questions an index must answer right first before it ships. The
  hard approval point `pointer-contract` is in the schema of the gates.
- Defines the soft approval point `ui` (change product-ui-from-design-system, spec §7.1), where a person reviews the
  prototypes of a UI design. Like `design`, it stops in every mode, and a factory config may set it to `auto` in
  unattended mode only. A graph's `ui` gate must re-run a node whose output is `ygg.ui/v1`, or the
  node a fanout that assembles `ygg.ui/v1` reads through its `over` (`CheckTypes`).
- Renders a product's starter files (change product-starter-files): package `starter` holds `Model` (the project,
  the compose version, the runtime realm's services with their `local` blocks folded in, the leaves with their
  resolved settings, ports, dev image and `make` commands, and the secrets), `Model.Check` and `Render(templates,
  model)`. Every file `X.tmpl` of `templates` renders to `X` in the umbrella with `text/template`, a closed set of
  functions and `missingkey=error`; a plain file, a symlink, a path outside the umbrella, a field the model lacks
  and a leaf with two settings of one name are refused. Odin builds the model; a realm's test renders its own
  templates with a fixture one.
- Validates configs against those schemas.
- Takes every interface change first: one PR here, plus one in each affected component (spec §1).

## Contracts

- A contract (`schema.Contract`) is a versioned data boundary of the factory (change typed-boundaries): an id such as
  `ygg.plan/v1`, a JSON Schema in `schema/` and a Go type. `Contracts()` lists them, `SchemaFile` names the embedded
  schema and `SchemaFS` hands the schemas to the work image.
- A schema uses only the shared keywords, sets `additionalProperties: false` on every object that has `properties`
  and a schema on every map, and leaves prose fields free text, bounded for safety only. Every agent output may carry
  `blocked` (`gungnir.Blocked`, a reason) and `notes`.
- `Validate` returns a `*ValidationError`: JSON pointers with a sentence each, sorted, at most 50, so the list can go
  back to the model. `Decode` reads one valid document and refuses unknown fields and a second document. It decodes the
  document that the schema judged, not the bytes once more. Every reader of JSON that has a schema (these two, the
  ledger line, a finding, a suite, a score, the delivery, the tracker protocol) refuses a key that one object holds
  twice, and names it.
  `DecodeAnswer` reads a session's whole answer: one document, bare or in exactly one code fence, and nothing else.
- The graph editor's two documents (change graph-editor, GE-T03), which no session returns. `ygg.graph-view/v1`
  (`GraphView`) is one pack as the page shows it: the pack's name, version, folder and `design_input`, the text of
  `graph.yaml`, the nodes (with `line` and `end_line`, `fields`, `implied`, a loop's `reviewers` and a
  `foreach`'s or `fanout`'s `body`), the refs (`back_to`, `reruns`, `reviews`, `from`, `deviation_from`, `over`,
  `input`) and the verdict. `GraphVerdict.Check` refuses a `machine` part after a `contract` part that refused.
  `ygg.graph-store/v1` (`GraphStore`) is what the operator can pick from: the graphs folder, the packs (or the
  error of a folder that does not load), the roles (each with its `reasoning`, `images` and `inactivity` where
  `factory.yaml` sets them) and the realms with their check ladders. It also carries the words of the graph
  contract as `about`, which is required.
- Defines the delivery record of a run in a copy (change run-copy-and-single-repository, R1): `delivery.json`
  (`DeliveryFile`, `Delivery`, `delivery.schema.json`), version 1, which Odin writes and no session returns. It holds the
  run's id and the list `repositories`, which may be empty. Each entry has its `path` from the project (`.` for the
  project itself, which an `umbrella` and a `single` have and a `leaf` has not), `kind`, `branch`, `base`, `landed` and
  `git_dir`, and `created` when the run made the repository. Its `state` is `pending`, `delivered` or `kept`; `kept`
  needs a `reason`. It MAY have `previous`, `address`, and `pushed` together with `pushed_at`. `ParseDelivery` refuses an
  unknown or a repeated key, a second entry for one path, a `run` that is no run id, a `branch` that is not
  `ygg/<run>`, a commit id that is not whole or is all zeros, and a `git_dir` that is relative or holds a control
  character. It refuses an `address` that starts with `-`, names a remote helper (`ext::`), has a scheme other than
  `https`, `http`, `ssh`, `git+ssh`, `ssh+git`, `file` or `git` (in lower case, as git has them), holds a control
  character, has a user or a host that starts with `-`, has a password in its user part, or has a user part (it may be
  a token) and does not go over ssh. It does not judge the path, the query or the fragment of a URL, and the message
  never repeats the address.
  `Delivery.Encode` refuses what `ParseDelivery` would refuse.
- The graph editor's two documents of a run (change graph-editor-watch, GW-T01), which no session returns.
  `ygg.run-view/v1` (`RunView`) is one run as the page shows it: the top line (`run`: status, state, lock, times,
  usage, the pause, the step at `position`), the pack the run pinned and whether it is still the same (`pack.state`:
  `same`, `changed`, `missing`, `refused`), the state, time, runs, loop, items and shells of each node, the tasks
  with their copies of the body nodes, the sessions that run now, the gate the run waits at (`waiting`), the names
  with no place (`unplaced`) and what was read of the ledger. A time is `{ms, since}`: `since` is there while it
  still runs, and the page adds the time from `since` to now. `RunView.Check` refuses a `stopped` run with no
  `waiting` gate, a `waiting` gate in another state, nodes under a `missing` or `refused` pack, and a `running`
  node in a run whose state is neither `running` nor `unknown`; `Decode` calls it. `ygg.run-list/v1` (`RunList`)
  is the runs of one project: each entry is a run (`graph`, `graph_version`, `status`, `state`, `created`,
  `updated`, `live`) or an `error` for a folder the list cannot read, never both (`oneOf`). Both schemas hold no
  pixel and no word of the page. A run entry MAY carry `product`, `leaf`, `brief` and `cost_usd` (RD-T02), and
  `undelivered`, the command that delivers a run that is done and not delivered (run-copy-T006); the
  `error` entry stays closed. `ygg.workspace-list/v1` (`WorkspaceList`) is the dashboard's workspaces, each with
  `name`, `running` and `total`. A date-time is checked by a `pattern`. A builder gives an empty array, never null, for every required
  list (a nil Go slice is written as `null`, which the schema refuses); tests hold the rule.
  A run, node, item or task of the view MAY carry `usage` (`RunViewUsage`, DD-T02): Gungnir's `Usage` (`in_tok`,
  `out_tok`, `cache_tok`, `turns`, `compactions`, `cost_usd`, `cost_estimated`, `billed_usd`) with `sessions` and
  `local_sessions`; it is absent where no session is placed. A negative figure is refused by the schema and by
  `RunView.Check`. `run.usage` (the head) is unchanged.
  The view MAY carry `answers` (`RunViewAnswer`, DD-T05): for each gate the graph editor's approve or reject route answered, the
  last `verb` (`approve` or `reject`), its `state` (`running` or `ended`), `since` and the cleaned last lines the process printed
  (`text`). It is absent, not empty, when no answer was given.
- The process record (process library, PL-T04): `ygg.process/v1` (`Process`) is `process.json` of a run built from
  library parts: the parts read (`ref`, `level`, `version`, `commit`, `sha256`), the parameters used (`path`, `value`,
  `layer`), the chain of parts of each node (`sources`), `flat_sha256`, `skills_sha256` and the `fingerprint`.
  `ProcessFingerprint` hashes the sorted `part` lines, the sorted `param` lines (value as canonical JSON, a duration as
  its string), `flat` and `skills`; it holds no commit, version or layer. `Process.Check` refuses unsorted or repeated
  parts and params, a missing commit unless `local`, and a fingerprint that is not the content's.
- The binding API contract (change binding-contract-and-scenarios, CS-T01): `ygg.contract/v1` (`APIContract`) is the
  contract step's answer, the API's whole contract as the text of one OpenAPI 3.1 document (`openapi`), which Odin
  publishes byte for byte. It is not the built-in source `api_contract`, a consumed leaf's own contract file. No node
  kind reads it: its rules are the contract's own, in `APIContract.Check`, so a step's `check` and `submit` refuse a
  draft. `APIContract.Operations` returns the operations (`APIOperation`: id, method, path) in the document's order, or
  a `*ValidationError` at pointers under `/openapi` that refuses a text over `MaxAPIContractBytes` (1 MiB, in bytes) or
  that does not parse as one OpenAPI 3.1 document (`openapi` 3.1.x, `info`, `paths`), a YAML merge key (`<<`) anywhere,
  refused before any other rule (a rule would read the mapping without what the merge brings in), a path outside
  `/api/`, a path item given as a `$ref` (the Go realm's authorisation rung cannot read one), no `GET /api/healthz`
  (`HealthPath`), an operation with no `operationId`, with spaces around it, over `MaxOperationID` (200) characters,
  other than an ASCII letter then ASCII letters and digits (the pattern of that rung), with another's or apart from
  another's only by the case of its first letter (the rung would name one test after both), an operation with no
  `responses`, a range key in lower case (`4xx`: the web realm's contract probe reads only `4XX`), and an error answer
  (4xx, 5xx, `4XX`, and a `default` with content) whose body has no reason code: a required string property of the body,
  or of a required object property of it, whose values are listed with `enum` or `const`, as the API template's health
  route gives its 503. Local `$ref`s of an answer or a schema are followed, and an `allOf` is merged, each schema once,
  with every definition of a property; a `oneOf` or `anyOf` is not read, and the refusal says to put the reason code in
  `properties`. Another file is not read.
- The scenarios (change binding-contract-and-scenarios, CS-T10): `ygg.scenarios/v1` (`Scenarios`) is the scenarios
  step's answer, Gherkin feature files (`files`: `name`, `text`) that Odin publishes to `docs/scenarios/`. No node
  kind reads it. `Scenarios.Read` reads them with a reader of a subset of Gherkin in the standard library, strictly
  inside what `@cucumber/gherkin` reads, and returns each `Scenario`: its id (`@S01`), its level (`@api` or
  `@browser`), the operations its "I call" steps name, and its pickle (tags, steps with the Background's first, doc
  strings as Gherkin makes them). Every construct outside the subset is refused by name. Given step patterns
  (`StepPattern`, `ParseStepPatterns`: Cucumber Expressions of literal text, `{string}` and `{int}`), every step must
  match one; `Scenarios.Check`, which a step's `check` and `submit` run, reads with none. The shared corpus
  `schema/testdata/scenarios/` holds the fixtures, the expected pickles, the step patterns and their matches, for
  Gleipnir's port of the reader and the web realm's runner.
- The change contracts (change change-graph, CG-T01, spec §3.5): `ygg.proposal/v1` (`Proposal`) is the proposal step's
  answer: `title`, `slug` (`^[a-z0-9][a-z0-9-]{0,59}$`), `why`, `changes`, `unchanged`, `leaves` and `success` (each at
  least one), `risks`, and `decisions` and `open_questions` in the shapes of `ygg.design/v1`. `ygg.delta/v1` (`Delta`)
  is the change-spec step's answer: `requirements` (`Requirement`: `id` `R1`..`R999`, `kind` `added`, `modified` or
  `removed`, `where`, `text`, `was`, `why`) and `leaves`. The schema holds which kind has which field: `added` has
  `text` and no `was`; `modified` has `text` and `was`; `removed` has `was` and `why` and no `text`. `Proposal.Check`
  refuses a leaf named twice; `Delta.Check` refuses a requirement id or a leaf named twice, and a leaf that is absolute,
  `.`, or holds `..`. With `blocked` set, the content fields may be empty, as in `ygg.design/v1`. The shared corpus
  `schema/testdata/changes/{ok,bad}/<kind>.<case>.json`, with the reasons `<kind>-bad.<case>` in
  `schema/testdata/reasons.json`, is for Gleipnir's session tool, which must refuse each bad case with the same reason.
- The method retrospective's contract (loop experiments LX-T14): `ygg.experiment-retro/v1` (`ExperimentRetro`) is the
  answer of the step that asks how the next experiment becomes fairer and better: `proposals` (at least one unless
  `blocked`), each with a `category` (`noise`, `power`, `gate`, `confounds`, `task-coverage`, `weights`, `judge-bias` or
  `tooling`), a `severity` (`high`, `medium`, `low`), a `text` and a `diagnostic`, which names the computed diagnostic it rests on
  (`noise_floor`, `power`, `gate_saturation`, `clear_share`, `order_effects`, `weight_dominance`, `judge_overlap`,
  `confounding` or `tooling_health`): a proposal with none is refused. It is an agent output. The corpus
  `schema/testdata/experiment-retro/{ok,bad}/experiment-retro.<case>.json` has the reasons `experiment-retro-bad.<case>` in
  `schema/testdata/reasons.json`.
- The loop, the realm and the stop of the scenarios (change binding-contract-and-scenarios, CS-T11):
  - `Scenarios.CheckAnswer(steps, operations)` is the check of the scenarios step's answer that Odin runs: given the
    web leaf's realm's step patterns and the binding contract's operation ids, it refuses what `Read(steps)` refuses,
    a step line no pattern matches, and an "I call" of an operation the contract lacks, at each line. Without either
    list (nil or empty) it returns `ErrAnswerCheckInputs`, the caller's mistake. It is `Scenarios.ReadAgainst(steps,
    operations)` with both lists; `ReadAgainst` skips the rule of a list it is not given, and is the reference of
    Gleipnir's port, which reads with the files the step's workspace holds. Its cases are in
    `schema/testdata/scenarios/answer/` (a contract, `ok` and `bad` fixtures, a fixture's own `contract.yaml` when it
    needs another, `reasons.json`), read with the corpus's `steps.txt`.
  - A loop part and a loop of the task's leaf take `scenarios: true` (`Loop.Scenarios`, `Node.Scenarios`): the loop
    runs the scenarios that are due as its last rung, and declares the input `scenarios`, so its implementer sees what
    it is checked on (`CheckTypes`); a loop may read them without running them. Computing them and running them are
    Odin's.
  - Such a loop takes `scenarios_timeout` (`Loop.ScenariosTimeout`, `Node.ScenariosTimeout`, CS-T11c), a duration in
    the form of `timeout` that bounds the scenarios rung in place of the ladder's fixed limit. Unset, the loop node
    takes `DefaultScenariosTimeout` (15m), as `attempts` takes `DefaultAttempts`. A written zero or less is refused, as
    `timeout`'s is, so a zero is never a written value that a parameter could also set. The key is refused on any node
    that is not a loop of the task's leaf with `scenarios: true`, and on a loop part without `scenarios: true`
    (`refuseStrayKeys` and `ParseLoop` give the reason, and the schemas' `dependentSchemas` refuse it too). A loop
    part's duration parameter may set it, and a graph's parameter sets it on an inline leaf loop or through the loop
    part's parameter (`tasks.implement.scenarios-timeout`).
  - The built-in source `scenarios` is the feature files of the scenarios the task names; like `screens`, only a loop
    and its reviewers declare it. The source `scenario_steps` is the step patterns file of the web leaf's realm; only an
    agent whose output is `ygg.scenarios/v1` declares it. The binding contract is no built-in source: a node reads it
    by the id of the contract node.
  - `pack.yaml` `scenarios` (`PackScenarios`): `check`, the command of the acceptance check that runs the scenarios,
    and `steps`, the step patterns file, a regular file under `devcontainer/checks/` (`ScenarioStepsDir`), where the
    guardrails guard the checks, reached through no link, whose patterns are all of the subset (`StepPatterns`). Only a
    realm with a leaf recipe and an acceptance stack sets it.
  - The implementer's `blocked` takes `contract: true` (`Blocked.Contract`): it finds the binding contract wrong, and
    the escalation is `contract-disputed`. The schema of every other output refuses it.
  - The soft approval point `scenarios` (`GateScenarios`) shows the scenarios beside the binding contract, before the
    plan. It stops in step-by-step and key-points and passes on its own in unattended mode, a row of the table in
    Odin's `gate.Decide`; a factory config may only set it to `stop`. It adds a stop and changes no other.
- The resolver (process library, PL-T06, spec §3.7): package `process` (`Resolve`) reads a graph part and the parts it uses
  through each library's `fs.FS` and gives the flat schema-2 graph Odin runs: an inline node as written, a step use as an
  agent node, a loop use (`implementer: leaf`) as a `realm: leaf` loop with its reviewers from their steps. Input names bind by
  `bind` or by scope, and `input_names` records a name that differs from its node id. Each prompt is copied to
  `parts/<library>/<level>/<part>/<file>`, which the flat node names. It refuses the level order, a missing library, part or
  file, a symbolic link or a file that is not regular, a manifest above 1 MiB, and more than 5000 files or 64 MiB read from a
  library (Odin's realm limits). It parses its output back with `ParseRunGraph` and checks the prompts with
  `Graph.CheckPromptFiles` (`CheckPrompts` on files in memory), naming the part each refused node comes from. It imports
  only Gungnir, the standard library and yaml.v3. A graph use (an include, PL-T07) adds the included graph's nodes, with
  ids `<use id>--<id>` when the use has an id and their own ids when it has none; every reference inside is renamed the
  same way, and `input_names` keeps the names the prompts use. An included graph reads its `inputs` (bound at the use)
  and the built-in sources; the including graph reads only its `outputs`, by their resolved ids. `back_to`, `reruns`,
  `reviews`, `deviation_from`, `from` and `over` stay inside their part. It refuses an include cycle (with the chain),
  a top graph with `inputs` or `outputs`, and two nodes of one resolved id (naming both sources). `Record.Sources` maps
  each resolved id and each reviewer's session key to its chain of parts. Parameters (PL-T08, spec §3.5): the top
  graph's take `--set` (`Request.Run`), then factory.yaml (`Request.Factory`), then their default; inside, a use's
  `with`, then the graph parameter whose `sets` path reaches it (through bodies and includes, by their ids; the nodes of
  an include with no id as if inline), then the part's default. A `with` on what a graph parameter reaches, a field a part writes and also a parameter sets, a field
  or parameter two parameters set, and a path that reaches no node, a field that does not fit the node or a parameter
  the used part does not declare (or of another kind) are refused. A `graph` parameter's value must hold every gate of
  its default's, counted by approval point on both graphs as resolved. `Record` gets every parameter's value by its
  path (`tasks.implement.attempts`) and layer, sorted, and `graph`, `version`, `local` and `flat_sha256`; Odin adds the
  skills hash and the fingerprint. `schema.ReviewersFromSteps` gives a `steps` value's reviewers their part names as
  ids, for `ParseLoop`'s default and the resolver's value alike.
- The resolver writes the choice of an agent and a model at each step (change model-endpoints): the key `choice` of an agent
  or a loop node and of a reviewer in the flat graph, with the `graph` that made it, `<library>/<graph>`. One map for the flat graph
  could not say it, since two included graphs may both have a `reviewer`. The role that the step has in this run
  decides, also one that a parameter gave. The graph that wrote the step or its use answers first. Where it says nothing of the
  role, the nearest graph around it that does answers, for that role alone. Where none does, the key is left out, so a graph
  without `roles` has the flat graph and the hash that it had before. A graph whose `roles` hold a role that no
  step takes, neither in this run nor with the graph's own parameters, is refused.
- The words of the graph contract (change graph-editor, GE-T15) are in `schema/about.go`, so the page that explains
  a graph and the rules that check it have one source. `AboutKind(kind)` gives one sentence for each node kind and
  for `reviewer` (`KindReviewer`), `AboutField(key)` one for each key that `graph.schema.json` allows on a node or
  on a reviewer, and `AboutSource(name)` one for each name of `BuiltinSources()`. A key that several kinds take,
  such as `from` or `reviews`, has one sentence, true for each of them. A sentence is one line of plain text of at
  most 200 characters: it ends with a full stop, says what the thing does in a run and names no person.
  `AboutContract(c)` gives the `description` of the contract's schema file, whole and unchanged, so it may be
  longer. Each of the four gives `""` for a name it does not know. `About()` returns them whole as a
  `GraphStoreAbout`: the maps `kinds`, `fields`, `sources` and `contracts` (by contract id), each from a name to
  its sentence, which is what a store's `about` holds. The store's schema requires the four maps and refuses an
  empty sentence. The tests walk the kinds and the keys of `graph.schema.json` from its `nodes` down,
  `BuiltinSources()` and `Contracts()`, so a kind, a key, a source or a contract with a schema file that has no
  sentence fails them, and so does a sentence for a key the schema no longer has.
- Every agent node, every loop (its implementer) and every reviewer of a graph declares `output`, one contract of
  `Contracts()`, and may declare `input`: node ids (that node's output) or the built-in sources (`brief`,
  `decisions`, `task`, `change`, `open_findings`, `check_results`, `rejection`, `refusal`, `record`, `date`,
  `design_input`, `earlier_ui`, `screens`, `realm_rules`, `api_contract`, `merged_files`, `scenarios`, `scenario_steps`, `resources`;
  `BuiltinSources()`). `resources` is the files an operator gives a run; every agent node, every loop (its implementer) and every reviewer may declare it, wherever it stands: at the top of the graph, inside a foreach body, before or after the grade, scratch or not. `inputs:` folders are gone. `ParseGraph` calls `Graph.CheckTypes`, which refuses a graph whose
  joins do not type-check and names the node and the field: an input with no source before it, a `reviews:` node
  or a `publish` source with no output, a `tasks` node whose `from` is not the plan (`ygg.plan/v1`), a gate's
  `deviation_from` that is not a conformance (`ygg.conformance/v1`), a node id equal to a built-in source, a loop whose output is not `ygg.implement/v1` or a reviewer's not
  `ygg.review/v1`, `task` outside a foreach body, `change`, `open_findings`, `check_results`, `screens`, `api_contract`, `scenarios` or `merged_files` for a node that is not a loop or its reviewer, `record`
  before the grade, `realm_rules` for a session that is not a scratch agent, `scenario_steps` for a session that is not
  an agent whose output is `ygg.scenarios/v1`, and a node a gate re-runs without `rejection` in its input or a `back_to` target without
  `refusal` (`rejection` is a person's gate rejection; `refusal` the factory's: readiness, merge, pointer or the
  owner-decision check). `Graph.CheckPrompts(dir)` is the load rule for prompts (ruling R66): a prompt names an
  input when it holds, in backticks, a built-in source or the id of a node of the graph that declares an output
  (`PromptInputs` reads that), and it may name only the inputs its session declares. It walks every agent node,
  loop, reviewer and foreach body, skips a session with no `prompt` (a realm's loop), and refuses a missing
  prompt file or a path outside the pack, naming the graph file, the node (and reviewer), the prompt and the input.
  Prose without backticks is not checked; a backticked name inside a fenced code block counts as named, so an
  example node id or a node's own id is written as plain prose. `ParseGraph` does not call it, since it has no pack folder; the
  fixture `testdata/graphs/software.yaml` has no prompt files beside it, so it is not run against it. After
  the `grade` node only a read-only or scratch agent that outputs `ygg.retro/v1` may follow.
- `ygg.ui/v1` (`UI`) is the UI design stage's answer (Yggdrasil v0 spec §4.2): screens, flows, one XHTML prototype
  body for each screen, and the product's own components as recipes. A recipe's rule for a part and state sets style
  properties to custom properties of the token contract only, each property from its own family, and lays the part
  out with a closed list of layout properties whose values call no function but `repeat`, `minmax`, `calc`, `min`,
  `max`, `clamp` and `fit-content`. `UI.Check` holds those rules; whether a token is set by the run's `tokens.css`,
  and what a prototype may hold, are Odin's to check, since only it has the design input.
- The UI design in three stages (change ui-design-per-screen, UI-D01). `ygg.ui-outline/v1` (`UIOutline`) holds the title,
  slug, summary, the `shells`, the screens without prototypes (id, name, address, purpose, the brief, the shell's name, the
  states, the product components used), the flows (a flow may end at `#existing-<id>`) and the
  components' names and purposes. `UIOutline.Check` refuses an id or an address used twice, a forbidden address, a flow to
  a screen the outline lacks, a state id used twice and a component no list names. `ygg.ui-recipes/v1` (`UIRecipes`) holds
  the recipes; its check is `checkRecipes`, the function `UI.Check` calls. `ygg.ui-screen/v1` (`UIScreen`) holds only
  what one screen session decides (layout, sections, components, prototype, the prototype of each state by id): a name,
  address, purpose, flow or recipe is refused. Odin joins the parts into `ygg.ui/v1` and holds the cross-checks (UI-D03).
  The rules of a prototype's markup are here too, so a screen session and Odin's join read one source:
  `PrototypeElements()` (each element with its own attributes), `PrototypeAttributes()` (the ones every element takes) and
  `PrototypeImages()` return copies, and `CheckPrototype(body, PrototypeContext)` reads one prototype against the
  reference's classes, the recipes' parts, the screen ids and the screen's product components. Odin still reads the design
  input and writes the pages.
- The brief, the shells and the kinds of state (change ui-design-quality, UI-Q05). A screen of `ygg.ui-outline/v1` holds
  its brief, `first_read` (one sentence), `primary_action` (may be empty) and `density` (`Densities()`: `compact`,
  `balanced`, `spacious`), and `shell`, the name of one shell or empty for none. The outline holds `shells` in place of the
  prose `shell`: at most `MaxShells` (4), each a `Shell` with a `name`, a `header` and an optional `footer`, written as
  prototype markup. A state holds a `kind` (`StateKinds()`): a `failure` is as before, with its `requirement`, at most
  `MaxStates` (2) for a screen; `empty`, `error` and `step` need no `requirement`, at most `MaxDesignStates` (4) for a
  screen. `UIOutline.Check` refuses a screen with no `first_read` or an unknown `density`, a screen that names a shell the
  list lacks, a shell named twice, a shell whose markup a prototype may not hold, a third failure, a fifth state of the other
  kinds and an unknown kind. It reads a shell with the outline's own screen ids as the pages a link may go to, and without
  the classes, which only the design input holds: Odin reads each header and footer again with
  `CheckShell(markup, PrototypeContext)`, which also returns the markup to write. A shell shows base components only: a
  product component and a part of a recipe are refused. `ygg.ui/v1` carries the same fields and `UI.Check` the same rules,
  all optional there: a design written before them has no brief and no shell, and its state with no `kind` is a failure
  (`State.IsFailure`), so a kept run and a published `ui.json` are still read. An outline written before them is refused.
  `ygg.ui-screen/v1` takes the prototype of up to 6 states.
- The layout of a prototype (change ui-design-quality, UI-Q03). The design input's reference stylesheet holds four layout
  classes, `LayoutClasses()`: `ds-page`, `ds-stack`, `ds-row` and `ds-grid`. The stylesheet is the list: Odin reads the class
  names from it into `PrototypeContext.Classes`, and the steps `data-gap` takes into `PrototypeContext.GapSteps` with
  `GapSteps(stylesheet)`, which reads each `[data-gap="N"]` selector once. `MissingLayoutClasses(classes)` lists what a
  class list lacks, and `LayoutRefusal(classes)` is the reason Odin's design input check gives for a stylesheet that lacks
  any: it says to regenerate the reference. `CheckPrototype` refuses a prototype that is not one `main` element, a `main`
  inside `main`, and the navigation (the class `ds-nav` or `data-component="navigation"`), which belongs to a shell. The
  content of `main` sits in one page frame: exactly one element has the class `ds-page`, and it is `main` itself or the only
  element in `main`, with no element and no text beside it. `data-width` is refused off the frame and with a value other
  than `narrow`. `data-gap` is refused on an element with none of `ds-stack`, `ds-row` and `ds-grid`, and with a value that
  is not one of `GapSteps`; a context with no steps does not read the value. A logo and a mark are named by their file of
  light mode: `PrototypeImages()` is `logo/logo.svg`, `logo/mark.svg` and `placeholder.svg`, and `logo/logo-dark.svg` and
  `logo/mark-dark.svg` are refused with a reason that names the light file. `DarkImage(light)` returns the file of dark
  mode that Odin's page shows. The names are fixed, so the check does not know whether the company has a mark: Odin
  refuses `logo/mark.svg` when the design input has no such file. `CheckShell` holds the rules of `data-gap` and of the
  logo, and refuses a `main` element; a shell holds the navigation, needs no `ds-page`, and its `data-width` is not read.
- The static rules of a prototype (change ui-design-quality, UI-Q04): the part of the measured check that needs no
  drawing. `CheckPrototype` holds them, and each reason names its element by its first words. A paragraph (`p`, with all
  it holds) has at most `MaxParagraphWords` (30) words. A prototype has at most `MaxPrototypeWords` (90): the text of
  everything in `main`, with headings, labels, buttons, list items and table cells. The text of an `option` and every
  attribute are not counted. A word is a run of characters that are no space (`strings.Fields`); each text is counted
  alone, so a word that an element parts counts as its pieces in the prototype and as one word in its paragraph, where a
  `br` parts two words. A screen's prototype and each state's are counted alone. `PrototypeContext.PrimaryButton` is the
  button variant the company chose, which Odin reads from `tokens.json` `components.button`. A button is a `button`
  element or an `a` with the class `ds-btn`, and its variant is `data-variant`. A `section` holds at most one button of
  the primary variant, and so do the buttons in no `section`, taken together; the reason names the section by its first
  heading and says that the secondary button is `outlined` (brand tools spec §5.5). A context with no variant does not
  count the buttons. Nor does one whose variant is `outlined`: the primary and the secondary button are then the same
  variant, and the markup does not say which a button is. A link (an `a` without `ds-btn`) and a button that follow each
  other as children of one element, with nothing but white space between them, are refused unless the element has the
  class `ds-row`, `ds-stack` or `ds-nav`, or holds text of its own (a link in a sentence). A run of links and buttons
  gets one reason, about its first two. An element with the attribute `hidden` is read as any other: the check draws
  nothing. No static rule is said of markup that is not well formed. `CheckShell` holds the paragraph's budget, the
  primary button and the link beside a button, and no budget of the whole; `UIOutline.Check` and `UI.Check`, which have no
  design input, hold the paragraph's budget and the link beside a button in a shell.
- The design review (change ui-design-quality, UI-Q09). `ygg.ui-review/v1` (`UIReview`) is one review session's answer
  about one screen: `screen`, `decision` (`pass` or `hold`), `findings` (at most `MaxReviewFindings`, 6), `keep` (what
  the next answer must not lose) and the `notes` and `blocked` of every agent output. A finding (`UIReviewFinding`)
  holds `widths` (390, 1280 or both, `ReviewWidths()`), `mode` (`light` or `dark`), `state` (a state id, or the empty
  string for the screen itself), `seen`, `change` and `verify`, none of the three blank. `UIReview.Check` refuses a
  hold with no finding and a pass with one, which the schema does not say, and holds the schema's rules too, for a
  review that Odin builds. The review's role in the factory's graphs is `design-reviewer`: role names are open
  (`factory.yaml` `roles`), and its model must read images at its endpoint (`EndpointModel.Images`); whether the role is
  set is Odin's to check.
- The rendered check (change ui-design-quality, UI-Q07). Odin draws each prototype with the web realm's pinned browser
  and refuses on measured rules. Gungnir holds the two keys and the numbers, and draws nothing. `pack.yaml` `leaf.renders`
  names the check that draws prototype pages: a key of the pack's `checks` that is not in `leaf.checks`, in a realm with
  `leaf.ui: true`. A realm with no `leaf.renders` draws nothing. A `fanout` that assembles `ygg.ui/v1` may say
  `render: skip` (`RenderSkip`), for a realm with no pinned browser: Odin draws no prototype, and the static rules still
  hold. `ParseGraph` refuses the key on a node of another kind and on a fanout of another contract, each with one
  sentence. It also refuses `render: skip` on a fanout that reviews (a review node and `reviews` above 0, the default of 2
  included): a review judges the pictures of the rendered check, so the graph sets `reviews: 0` or drops `render: skip`. The numbers are in `ui_prototype_rendered.go`, as first guesses to revise after the paid runs, in pixels:
  `MinSideGap` (12, between the content and a side of the window), `MinPressableGap` (8, between two elements a person
  presses), `MinLoneLinkHeight` (24, a link that stands alone), `MinBlockGap` (4, between two blocks that follow each
  other) and `DarkWidth` (390, the picture of dark mode). The light pictures are at `ReviewWidths()`: there is one list.
  `LineChars(stylesheet)` reads the character limit of a line from the reference stylesheet, the `max-width: Nch` of the
  rule `.ds-page :where(p, li, dt, dd):where(:not([class]))`, and returns 0 for a stylesheet with no such rule.
- Reviewer screenshots (change reviewer-screenshots, RS-T02). A screen of `ygg.ui/v1` has an `address`: one leading `/`,
  concrete sample values, an optional query, at most 200 characters of `A-Za-z0-9._~-/?=&`. `UI.Check` refuses `//`, `/api`,
  `/styleguide`, a dot segment and an address two screens share. A screen may hold `states` (at most 2 failures): a failure
  with an id, a name, the `requirement` of the specification and its own prototype. A task of `ygg.plan/v1` and a feature of
  `features.json` may hold `screens` (at most `MaxViews`, 3): a `View` is a screen id, alone or with a state id and the
  `ViewAnswer` (method, path, status) that brings the state about. Whether a view is in the design is the DoR check's, which
  is Odin's. `pack.yaml` `leaf.captures` names a check of `leaf.checks` that photographs screens. The source `screens` is
  the kept pictures of the attempt; like `change`, only a loop and its reviewers declare it.
- The parts of a plan (change changes-across-repositories, cross-repo-T002). `ygg.plan/v1` MAY hold `parts`, one `Part`
  for each repository that a task names as its `layer`: `repository`, `alone` (why it is safe to merge when no other part
  follows) and `needs`. A `Need` names another part's `repository`, with a `reason`, and MAY hold `files` (1 to
  `MaxNeedFiles`, 20, paths from the top of that repository) and `live` (what has to be live, and why). `CheckParts`,
  which `Plan.Check` calls, refuses a repository that comes twice, a part with no task and a task with no part, a need of
  the part itself or of no part, a ring, a task that depends on a task of another part that its own part does not name in
  `needs`, and a file that is absolute, not in its shortest form, has `..`, starts with `.git`, or holds a backslash or a
  control character. Its error tells every fault, one on a line, with what to change; the ring and the dependencies are
  looked at only when the parts and their needs are sound. `ygg-submit` judges by the schema alone, so the descriptions
  of `plan.schema.json` say these rules, and `files` has a pattern for the simple ones; a session learns of the others
  from Odin, after it ended. `CheckParts` passes a plan with no parts, and does not judge a blocked one. A `tasks` node MAY have
  `parts: true` (`Node.Parts`), which no parameter sets; every other kind refuses the key. Whether a plan has the parts
  that its graph asks for, what meets a need, and the order of the parts are Odin's.
- A run of several parts (change changes-across-repositories, cross-repo-T003). The hard approval point `part-done` stops
  a run before a part that waits, in every mode; no config overrides it, and a graph that places it is refused. The source `merged_files` stands for the files
  that a part's needs name, at the merged commit; like `api_contract`, only a loop and its reviewers declare it, and
  Odin puts them in the session's input folder. The ledger has the events `part_delivered`, `part_merged` and
  `part_live`, with `ygg.part.repository`, and `ygg.person.login`, the login name of the person who answered, which no
  report, record or published document may hold. The schema wants the repository on each of the three, and takes the login
  name only on `gate_approved`, `part_merged` and `part_live`. `ygg.run-view/v1` MAY have `parts` (`RunViewPart`), in the plan's order:
  `repository`, `state` (`todo`, `waiting`, `building`, `delivered` or `merged`), the `lines` of the gate for a part that
  waits, and `merge_first`, the parts to be merged before it. `RunView.Check` refuses parts that do not hold together, and a part that waits in a run that is not stopped.
- What an answer was bound to (change a-run-that-waits). `gate_approved`, `gate_rejected`, `part_merged` and `part_live`
  MAY hold `ygg.gate.seen` (`Seen`): the stop's `code` (8 hex digits), what the stop `shown` (at least one `SeenItem`, a `kind`
  of `gate_file`, `output`, `file` or `commit`, a `name` and a `hash`) and the hash of what the person `given`. A `name`
  is a relative path with no `..` segment, backslash or control character, and no `~` at its start; a `hash` is a
  SHA-256, and only a `commit`'s may be git's 40 digits. It holds
  no name of a person, an account or a machine, and no other event takes it. An answer at `part-done` can leave the run
  there and write only `part_merged` and `part_live` lines. The `waiting` gate of `ygg.run-view/v1` MAY
  give the code as `seen`.
- A scratch agent MAY declare `when: ui-realm` (`WhenUIRealm`): it runs only when the spec among its inputs names a
  leaf of a UI realm. `CheckTypes` refuses one with no `ygg.spec/v1` input.
- The source `earlier_ui` stands for the screens and product components of the project's earlier UI designs (change
  screen-model). Only a scratch agent may declare it; as with `design_input`, `CheckTypes` accepts the name on any
  session, and refusing it elsewhere, like reading the designs, is Odin's.
- The source `api_contract` stands for the contract of the leaf that the task's leaf consumes, at the commit the project
  records for it (change contract-input). Like `screens`, only a loop and its reviewers declare it: Odin copies the file
  into the leaf. `pack.yaml` `leaf.contract` names the contract file a leaf owns, and `leaf.contract_copy` names where a
  leaf keeps its copy of a consumed leaf's contract (`path`) and the check of `leaf.checks` that compares the two
  (`check`); each path is a regular file of the template. Finding the consumed leaf and its file, and writing it, are
  Odin's.
- `pack.yaml` `leaf.standalone` describes the leaf when it consumes no other leaf. Its keys are `template` (required: a
  folder of the realm that holds every file of `leaf.first_commit`; it need not hold `leaf.contract_copy.path`),
  `needs`, `settings`, `make`, `checks` (the ladder) and `commands` (check commands by name). The load refuses an
  unknown key; a template outside the realm, not a folder, or missing a first-commit file; an unknown or repeated
  need; a setting whose need is not in `leaf.standalone.needs`, or with `consumes` (a standalone leaf consumes no
  leaf); a make command that is not one command line; a ladder check that neither the pack's `checks` nor `commands`
  defines, or one named twice; an empty command; a ladder without the `leaf.captures` or `leaf.contract_copy` check
  when those are set, or with the `leaf.renders` check; and the block beside `leaf.contract`. `Pack.Standalone`
  returns the pack as a standalone leaf sees it: the block's own needs and settings, nothing inherited; the block's
  template; the pack's checks with `commands` laid over them; `make` and the ladder from `leaf` when the block names
  none. It shares no slice or map with the pack. On a pack without the block it returns the pack itself.
- The source `realm_rules` stands for the rules of the run's realms: each realm's name, its version and the
  `AGENTS.md` of its template (change given-up-tasks). Only a scratch agent may declare it, and here `CheckTypes`
  itself refuses it on a loop, a reviewer or an agent in a leaf, with the node's name: such a session has the
  leaf's rules beside it. Which realms a session gets, and reading their files, is Odin's.
- `Task.Output` names the contract a session returns, and `Result.Submitted` holds the output document of the last
  accepted `submit`; when that call named a draft file, the adapter reads the file from the workspace. An adapter that hands outputs back through `ygg-submit` implements `Submitter`.
- `Task.Gateway` (`SessionGateway`: the gateway's address and the session's placeholder, or nil) says how a session
  reaches its endpoint; it is nil only for an adapter that needs no place. Its `String` and `GoString` hide both, so a
  task printed with `%v`, `%+v` or `%#v` holds neither. `Task.Model` is the endpoint's own name for the model.
- `Task.Images` lists PNG files in the session's working folder (relative paths, no `..`; `Task.CheckImages` refuses the rest).
  An adapter that reads images implements `ImageReader`; one that does not implement it reads none. A task with images
  goes to an adapter that reads them, or the session fails before it starts; no image is dropped. `images` of a
  model at its endpoint (`EndpointModel.Images`, false by default) says that it reads images; `claude-code` reads them
  whatever a config says.
- `roles` of `factory.yaml` may be absent or empty, since a graph can choose everything (change model-endpoints). An entry
  holds an `agent` and a `model` together, or neither and only limits (`inactivity`); one without the other is refused,
  and so are `reasoning` and `options` without the two. `Role.Agent` is then empty, and a reader must not look it up as
  an adapter. Whether each step of a graph has an agent and a model is Odin's to check.
- `roles.<role>.inactivity` (a Go duration from `30s` to `1h`, such as `10m`) sets how long an adapter waits for a
  session's output before it stops the session (`Config.Inactivity`); unset means five minutes for `opencode` and no limit
  for `claude-code`. `scripted` roles ignore it, and the factory check refuses a value that is not a duration in that range.
- `roles.<role>.options` (`Role.Options`, a map) is the adapter's own block, such as `options: { script: toy.yaml }` of a
  `scripted` role. The JSON schema asks only for an object; after its other checks the loader calls `Adapters.CheckOptions`
  for every role with an agent, and `agent.Registry` holds the block to the `Options` schema of the adapter's spec (`schema.ValidateOptions`).
  An unknown key, a wrong type or a missing key is an error of one line that names the role and the key, such as
  `role designer: options: unknown key "scrpt"`; an adapter whose spec has no schema takes no options. `script:` is no
  longer a field of the role.
- `wait` (a duration of one unit, such as `12h`, or `0`; change a-run-that-waits) says how long a process stays at an
  approval point for its answer. Absent (`Factory.Wait` is nil) means the factory's own time, and `0` that no process
  stays; a negative one and a word are refused. The `waiting` gate of `ygg.run-view/v1` MAY give `until`, the time at
  which the waiting process ends.
- `workspace` (a name such as `example-studio`: `^[a-z][a-z0-9-]{0,31}$`, never `a` or `api`; `ValidWorkspace` holds the rule) names the workspace of the run dashboard; unset means none, and the factory check refuses any other value.

## Layers

A repository's place in the tree of layers (change layers-resolve-show-check). A layer is a repository that another names
as its `parent`.

- `.ygg/guardrails/hierarchy.yaml` (`schema.HierarchyFile`, `Hierarchy`, `hierarchy.schema.json`) holds `version: 1`. It MAY
  hold `parent`, one address; `children`, a list of addresses; `joining`, a list of `repository` and `until`, a day; `left`,
  a list of addresses of repositories that are rightly gone from the list of a lower layer; and `hosts`, a list of host names, each with a port or without, and with no pattern. A repository in `children`, one in
  `joining`, one in `left` and a name in `hosts` is there once, in whichever spelling. A file with no `parent` is that of the top of a tree. Any other key is refused, with the file and
  the key in the message.
- `LoadHierarchy` reads the file of a working tree. A missing file or folder wraps `fs.ErrNotExist`, so the caller first
  shows that the folder is the top of a repository. A link at `.ygg`, at
  `.ygg/guardrails` or at the file, and a folder or another file that is not a regular one there, is refused, and never
  counts as a missing file.
- An address (`Address`, `ParseAddress`) is `https://<host>/<path>` or `ssh://[<user>@]<host>/<path>`. It is refused when it
  has another form, a password, a user name with `https`, a query, a fragment, an empty path, white space or a character
  that does not print. Each segment of the path is judged as git and the server read it, with `%61` as `a`: it is refused
  when it is empty, `.` or `..`, or holds a `/` or a character that does not print. `%20` is allowed. Host and user hold
  only letters, digits, `.`, `-` and `_`, neither starts with `-`, no part of a host between, before or after its dots is
  empty, and a host MAY end in a port. No message repeats an address, and one that names a key shows an address in it
  without its user and password. An `https` address with a user part is refused also when that part is no secret, such as
  the name of an organisation before the host (`https://<organisation>@<host>/<path>`), which some hosting services offer
  for a clone: write it without that part.
- `ParseRemote` reads an address of `.gitmodules` or of a remote. It MAY also have the form `git@<host>:<path>`, which is
  kept as written: git asks the server for `<path>` then, and for `/<path>` with `ssh://`. No `%` is decoded in this form. A
  relative one is resolved against the address of the repository that holds it, and keeps the form of that one. Another user than
  `git` in the short form is refused; write `ssh://<user>@<host>/<path>`. When the remote `origin` has a form that is
  refused, `--repo <owner>/<repository>` gives the address of the repository instead, on `github.com` only.
- `Address.Same` says that two addresses name one repository: host and path agree. The scheme, the user, and a `.git` or a
  `/` at the end do not count, nor does the case of the host, and on `github.com` that of the path. The path is compared decoded. A port counts.
  On a plain ssh server two addresses may count as the same and be two folders: `git@h:a/b` is below the home folder and
  `ssh://git@h/a/b` is not, and `~` in `ssh://alice@h/~/x` and `ssh://bob@h/~/x` is the home folder of each user.
- Strict YAML (`DecodeStrictYAML`): the file is refused when it is not UTF-8, does not parse, is larger than 1 MiB, holds
  a byte order mark (U+FEFF) anywhere but at its very start, since other readers indent the line after it otherwise, or holds
  a second document, a key twice, a key that is no string, a tag of any kind, an anchor, an alias, a merge key `<<`, a
  number that is not finite or more than 10,000 values (each scalar, list and mapping is one; a key is none). The message names the file, and the line where there is one. `DecodeLintConfig` is the same for
  `.pre-commit-config.yaml`, but it resolves aliases. It refuses an alias inside its own anchor, and counts an
  alias as all that it stands for: more than 10,000 values or more than 1 MiB of text is refused then too. `factory.yaml` and the other files are not read
  as strict YAML.

- The package `layers` checks a chain of repositories, from the top layer down. A `Level` is one of them: the files that the
  check reads, which are `standards/**/*.md`, `standards/**/*.yaml`, `.ygg/guardrails/hierarchy.yaml`, `.gitmodules` and
  `.pre-commit-config.yaml`, and each odd path that stands where the check reads. No command uses the package yet.
- One function judges the odd paths of a working tree and of a commit. A symbolic link is a problem at `standards`, `.ygg` and
  `.ygg/guardrails`, below the first and the last, and at the two files. A submodule, or a folder that holds `.git`, is a
  problem there too, but below `standards/` it is left out, unless it stands at `standards/urd`, or at or above the path of a
  data file of a layer above. A plain file in the place of a folder that the check expects is a problem, and so are a folder in
  the place of a file, an empty folder in the place of either, and a file that cannot be read. An empty folder is what a
  submodule leaves that is not checked out.
- A file larger than 1 MiB is not read, and is a problem. So is a name that a person takes for one that the check reads:
  `hierarchy.yaml`, `standards/urd/exceptions.yaml`, `standards/hvergelmir/baseline.yaml` or a data file of a layer above, in another
  case or with `.yml`, and a file below `standards/` with `.yml`, `.markdown`, `.mdx`, or `.md` or `.yaml` in another case. The
  message gives the right name. At the top of the repository this holds for `standards`, `.ygg`, `.gitmodules` and
  `.pre-commit-config.yaml` too, and for `.ygg/hierarchy.yaml`, which belongs in `.ygg/guardrails/`.
- `Source` reads a layer from its host: the head of the default branch, or one commit. The one with git fetches into a new
  folder below the system's temporary folder, which is removed after each read. It fetches the names first and then only
  the files that the check reads, and reads them as git objects: nothing is checked out, and no hook runs. The odd paths of a
  commit are those of a working tree, but for an empty folder, which git does not keep.
- A layer is refused when it has more than 1,000 files that the check reads, a fetch of more than 10 MiB, a list of names of more
  than 10 MiB, a path of more than 4,096 bytes, a file of more than 1 MiB or files of more than 10 MiB together. Each limit is
  asked before the next step, and `ulimit -f` of `sh` stops a fetch that is too large. Each git command ends after 60 seconds, takes
  no more than 64 MiB of memory for one object (`GIT_ALLOC_LIMIT`), and leaves nothing running that it started. A top folder that is not in
  git's order is refused, since git does not find what stands in the wrong place. An error is one line, with the address and what git says. This needs `sh` and a repository with SHA-1 IDs, and does not
  run on Windows.
- A fetch uses the operator's git settings: a credential helper is asked, `insteadOf` counts, and so does a header that is set for the
  host alone. It gives nothing else away. Only https and ssh are used, also where a setting says otherwise. A header or a cookie file
  that is set for every host is not sent; git has no way to leave out that header alone for a host that has one of its own, which
  gets both. No redirect is followed, and the message says to write the address it leads to. No host can send git to a second
  one for a part of a repository.
- An `insteadOf` that lets the address choose the host of a password is refused. git takes the value for the start of a text, so
  `https://github.com` with no `/` at the end also counts for `https://github.com.other.example`.
- No askpass program and no terminal is used, and a helper is told with `credential.interactive=false` to ask nobody. The ssh command is
  the operator's, chosen as git does, with `-o BatchMode=yes -o ForwardAgent=no` after it, unless `ssh.variant` or its name says that it
  is not OpenSSH. A connection that the operator's ssh keeps open for later (`ControlPersist`) stays open, as after any git command of
  theirs. A helper that goes on in the background, as `git credential-cache` does, ends with the fetch if the fetch started it.
- What the operator has set for every host, any address of a `hierarchy.yaml` gets, and the check cannot tell: a helper that answers for
  every host, a `default` entry in `~/.netrc`, and a global `http.sslCert`. In an ssh command, their own `BatchMode=no` or `-A` counts
  more than what is added. While a fetch runs, git shows the whole address that an `insteadOf` gives, its password too, in the arguments
  of its own https program, which every user of the machine may read.
- A host must take git's protocol 2, or give a file by its ID in an older one. An ssh server that drops `GIT_PROTOCOL`, or a shared
  connection that was opened without it, may lead to a message that says so.
- An `insteadOf` that leads to `https::` or `ssh::` is refused. git takes such a word for the name of the program that fetches, and hands it
  the rest unseen.
- No git command of the package runs a hook, from a folder or from a setting, or `core.fsmonitor`, and those on what was fetched, and on the repository that is checked, read
  no setting of the operator. They may read a checked repository that belongs to another user. None gets the variables that tie git
  to a repository, but `GIT_INDEX_FILE` for the one call that reads the index, nor `CLAUDE_CODE_OAUTH_TOKEN`, `OPENROUTER_API_KEY` and
  `YGG_TRACKER_TOKEN`. It gets every other variable. No message holds a password that stands in an address.
- **When a fetch fails,** the message is one of a few sentences of the check, or says to run `git ls-remote` with the address. No word of a host
  is repeated: it stands in many of git's own lines, and a host over ssh can write any line it likes. The sentences are in `knownFailures`.
- Rules: a heading `## <ID> (MUST|SHOULD|MAY) <title>` in `standards/**/*.md`, outside fenced blocks, is a rule. An ID is there
  once in the chain, and a prefix belongs to the highest layer that uses it. A `Tightens:` line, the first line with text
  under the heading, names rules of a layer above, with no stronger word than the rule's own, or `none`.
- A heading that a reader takes for a rule and that is not in that form is a problem, and never nothing. This is stricter than the
  company's script. It counts for a heading of any level, also one with spaces before it, one that is underlined, one in a list, a
  quote or HTML, and one whose ID holds markup, an entity, a character that does not show, small letters, or a letter or a hyphen
  that only looks like the right one. Such an ID in small letters counts when a rule of the chain has its prefix, so `## sha-256` is an
  ordinary heading. A heading that holds `(MUST)`, `(SHOULD)` or `(MAY)`, in any case, counts whatever it starts with. A `Tightens:` line in a rule that is in another place or form is a problem too, and so is a
  fenced block with no end. `layers/markdown.go` reads the blocks as CommonMark has them, as far as this takes, and stops with a
  problem at more than 100 lists and quotes in one another.
- Known limits, which pass in silence: `<h2>` behind other text or tags on its line, or with its ID on the next line; `Tightens:` inside
  running text or a table; and footnotes, an extension of GitHub.
- Data: `standards/**/*.yaml` is read as strict YAML and merged from the top down, but for `standards/urd/exceptions.yaml`. A
  list keeps every entry above, a mapping merges key by key, a scalar is equal, and a number moves only in its stricter
  direction. The one direction that is known is that of `images.min_age_days` in `hvergelmir/baseline.yaml`, higher; it is in
  a table in `layers/data.go`. `14` and `14.0` are equal, `14` and `"14"` are not, and `true` is no number. The merged data
  (`Merged`) names the layer that set each value and each entry of a list. A value that is refused does not enter it.
- A day without quotes in a data file is a moment for the strict reader, `2026-12-25T00:00:00Z`. The merged data keeps that form, and a
  message shows the day. Two values that differ and would look the same, such as `14` and `"14"`, are shown as JSON.
- Exceptions: `standards/urd/exceptions.yaml` of each layer is a list of records with `id`, `rule`, `scope`, `what`, `why`,
  `approved_by`, `date` and `expires`, and no other field. `what`, `why` and `approved_by` are text with a character that shows. An ID has the form `EX-YYYY-NNN` and is there once in the chain. `rule` is a rule of the same
  layer, `scope` is `*` alone or names of repositories below that layer, and the two days are `YYYY-MM-DD`, with quotes or
  without. `expires` is the last day covered, in UTC. An exception that has expired is an error for the repository that
  holds it, and a warning for a repository in its scope and for a layer above the holder that checks it.
- The names below a layer come from a function, which is called once for a layer and not at all when its scopes are all `*`. When a
  name is not found and a repository below could not be read, that is no problem and no pass, but an error: the check could not check.
- A problem is printed on one line. A character that does not print, such as a line end or an escape in a key or a path, is
  written as its number (`\u000a`), so that no text of a layer starts a line of its own in a CI log.

### The command

`layers check [--children] [--parent <owner>/<repository>] [--repo <owner>/<repository>] [<dir>]` (`cmd/layers`) checks the
repository that holds `<dir>`, by default the current folder.

- A problem is one line, `layers: <repository>:<file>: <message>`, and a warning has `warning:` before its message. With `--children`,
  a repository below with neither has the line `layers: <repository>: ok`. What could not be checked is one line each on standard error.
- The last line is `layers: ok (<n> warnings); chain: top > mid > leaf`, or `layers: <n> problems; chain: ...`. When not all could be checked, it
  is `layers: <n> problems, and not all could be checked; chain: ...`. When the chain itself could not be read, there is none.
- The exit code is 0 with no problem, 1 with one, and 2 when it could not check all and found none, or could not print that it passed. A signal that
  ends it stops its git and removes its temporary folders first, with exit code 2.
- Bad usage is exit code 2, with the usage on standard error: a first word that is not `check`, an unknown option, one that is given twice or has
  a value of the wrong form, two folders, and a `<dir>` that is no folder or is in no repository (`IsUsage`).
- No option, variable or setting of the command changes where a layer is read from, which day it is, or which transports are allowed. A test
  gives these to the function `run` behind it. Another program does the same with `Resolve`, `GitSource`, the source that reads with git, and `Print`,
  which writes these lines after a first word of its own.

### The hook

`.pre-commit-hooks.yaml` gives the command to `pre-commit` as the hook `check-layers`. A repository names this one in its
`.pre-commit-config.yaml`, with `rev:` at a release tag, and its own layer:

```yaml
- repo: https://github.com/ouroboric-dev/gungnir
  rev: v0.1.0
  hooks:
    - id: check-layers
      args: [--parent, my-org/my-layer]
```

- The keys that decide whether it runs, and that its lines are seen, stand in the hook file. `stages`, `always_run` and `pass_filenames` hold
  whatever the top of the repository's config says of `default_stages`, `files` and `exclude`. `verbose` shows the warnings of a check that passed.
  It needs `pre-commit` 3.2.0, the first that knows the stage `pre-commit`; an older one stops with an error about
  `stages`.
- `pre-commit` builds the command once for each `rev:`, with the `go` of the machine, which may fetch the Go that `go.mod` asks for. Without one it
  downloads Go itself.
- **What it does not see.** `SKIP=check-layers`, a workflow that runs another stage, and one that does not run `pre-commit` pass it by, and so
  does `ci: skip` of the lint config on pre-commit.ci. The check reads no workflow; a person who approves a change of one does.
- **A merge commit** that `git merge` makes on a machine does not run it. The run in CI finds what is wrong then.
- **`--children` reads the default branch** of the checked repository. While that is over a limit of the reader, such as 1,000 files, 10 MiB or a file
  over 1 MiB, the check ends with exit code 2, also for the pull request that mends it. Take `--children` out of the `args` in that pull request, and
  put it back in the next one.
- **A repository that is not on its host yet** cannot pass `--children` in the layer that lists it, nor in the repository
  itself. Make it there first, then list it.

### The chain

`Resolve` reads the chain of a repository and makes every check of it.

- **What is read.** `Dir` may be any folder of the repository. One that is in no repository is an error, because a repository with no
  `hierarchy.yaml` passes as the top of its own tree. So is a folder in a submodule that is not checked out, and one whose nearest `.git`
  is broken or has its working tree elsewhere: git would go on to the repository around it. The repository itself is read from its working tree, and each layer above at
  its head, up to one with no `parent:`.
- **What stops it, with no result:** a wrong flag, a folder in no repository, a `hierarchy.yaml` that is invalid, a link or behind
  anything but regular folders, a layer that cannot be read, a ring of parents, and more than 100 repositories in the chain. Nothing is
  checked against a part of a chain.
- **A file that the check would read, or call a problem, and that is in the index and not in the working tree** stops it too: a sparse
  checkout left it out, or it was deleted. A name at the top that only looks right counts, and so does a submodule where a layer above
  has a data file. A removal on purpose counts once it is staged.
- **Which index says what is tracked.** `GIT_INDEX_FILE`, when that file is there and stands directly in the repository's own git folder, as in the hook of a commit.
  When it stands elsewhere, it may be that of another repository, and the repository's own index is asked too. One that cannot be read is an error.
- **Its address** comes from `--repo`, else from `GITHUB_REPOSITORY` on the host of `GITHUB_SERVER_URL`, else from the remote `origin`.
  A repository with a parent needs one. One without goes by the name of its folder when there is none. When the variables and `origin`
  name two repositories, the address counts as not known, and so it does when `origin` has two addresses. A user name before an `https` host in `origin`, and a user with a password, are left out and never printed.
- **Two addresses are the same** as `Address.Same` says, but here port 443 of `https` and port 22 of `ssh` do not count.
- **The children of a layer** are the submodules of its `.gitmodules` that are not below `standards/`, and its `children:`. git itself
  reads that file. One that does not parse is a problem, and so is a submodule with no name, no path, no address, two values for one of these,
  or an address that is refused. The same holds for a name or a path that has a `..`, a path that is absolute, is the top or starts with
  a `-`, and a path that another submodule has. A message shows 100 characters of a submodule's name.
- **The link.** A layer that does not list the checked repository is a problem, with the line to add under `children:`. That line has an
  `https` address that ends in `.git`; for an `ssh` host with a port it keeps `ssh`. `--parent` makes another parent, or none, a problem.
  Only the link of the checked repository is looked at. One that is missing higher up is found by the check of that repository.
- **Names of options** in messages are those of `Options.Flags`; when it is empty, `--repo`, `--parent` and `--children`.
- **Names.** A message names a repository by the last segment of its address, and by host and path when two of the chain share it.
- **A scope** that names repositories starts a walk below the layer that holds the record: its children, their children, and so on, each at its
  head and read once. It ends when each name is listed somewhere, also by a repository that cannot be read itself. When a name is not found and
  something below could not be read, the scope cannot be checked, which gives an error beside the result. The error names each such repository and
  why, the first ten of them. A `.gitmodules` with a problem counts, since it may lack a name, and so does a link or a name that only looks right in the place of
  that file or of `hierarchy.yaml`. The holder of the record and the layers above it are not below it, whoever lists them.
- **The limits of a walk.** A layer lists at most 1,000 repositories, those below `standards/` too; more is an error. One walk comes to at most 1,000
  repositories, with those that failed, and all walks of one check end after 10 minutes. What is left then counts as not read, and never as looked at.
- **Reading side by side.** With `--children` the check reads up to eight repositories at a time, each once, and holds at most seven that it has not
  come to. The checks themselves run one after another, so the result, its order and the exit code are those of reading one by one. Only what the
  check would read is read, until a limit ends it: then up to seven more may have been asked for. So a walk for a scope that starts above the checked
  repository, which may end at any name, goes one by one. A signal, or an end of the time, ends them all, and the check waits for each.
- **The hosts of a walk** are the layer's own, those of the repositories that it lists itself, and those under `hosts:` in its own
  `hierarchy.yaml`. What a repository further down lists on another host is not asked for, and the message holds the line to add. The `hosts:` of
  another layer opens nothing for this walk. A port is part of the host; the usual one, 443 for `https` and 22 for `ssh`, is left out in `hosts:`.
  In a check with `--children` the checked repository opens the hosts for the walks of the layers below it too.
- **The tree below** (`Options.Children`, `--children`). The checked repository and then every repository below it, at every depth, each read once at its
  head and checked against each chain by which it is found. Without the address of the checked repository the check stops. `Result.Below` holds those that
  could be read, without their files. A problem is given once, for the repository whose file holds it:
  - the repository names no parent, or another one than the layer that lists it;
  - all that a check of its own files finds, where an exception that has expired is a warning;
  - it is listed by two layers, a layer lists itself or one above it, or it is on a host that is not open, and then it is not in `Result.Below`;
  - a scope names a name that two repositories below the holder have.
  - its hook, as below.
- **The hook of a repository below.** Its lint config at the head holds the hook `check-layers` once, from `https://github.com/ouroboric-dev/gungnir`
  at a release tag `v<number>.<number>.<number>`, with the keys `id` and `args` and no other. The args hold `--parent` once, with the layer that
  lists the repository, and may hold `--children` once. `--parent` names a repository of github.com, so under a layer on another host there is
  none. Any difference is a problem, because a changed hook can pass in the repository's own lint and check nothing. So are a lint config that is
  missing or does not parse, a key that is there twice, and a merge key `<<`. The message for a
  missing hook says what to write. A `--parent` that names the repository's own `parent` gives no second problem beside that of the link. A text of the
  config that may hold a password is not repeated. An alias is read as what it stands for. A release that is older
  than the one in the checked repository's own hook is a warning. The hook at a pinned commit, and that of the checked repository, are not judged.
- **A child that joins** (`joining`). An entry says that the layer lists a child that does not name it yet. It is good up to its last day, in UTC,
  which is at most 30 days ahead, for a repository that the layer lists and whose head does not name the layer. Any other entry is a problem of the
  layer that holds it and has no effect; `--children` is needed to see that the child names the layer already. No other check looks at one, and the
  check of the child does not.
  - In the check of the layer that holds it, all that is found in the child and below it is a warning, with one more for the entry. So it is for a
    pinned commit of the child, unless that commit names the layer.
  - In the check of every layer above that one it softens nothing. Each such problem ends in `(joining: <layer> lists <repository> until <day>)`.
  - An invalid `hierarchy.yaml`, a repository that cannot be read and a host that is not open are never softened.
  - A heading of the layer itself that reads as a rule only since the child has rules with its prefix is a warning while the child joins, and a problem
    from then on.
  - A listing with a good entry does not make a repository listed twice. What is found under another layer too, where nothing is joining, counts
    as it does there.
- **A repository that is gone** (`left`). The check compares the tree of now with the approved one: the children that the checked repository still
  lists, each at the commit that its default branch pins, and all that these commits list, at the commits that they pin. So a layer below cannot
  choose what it is compared with, and a pull request that only moves the pin past a removal fails too.
  - A repository that the approved tree has and that nothing below lists now is a problem, `<repository> is gone: ...`, with the names of what was
    below it and the line to add to `left:`. A move inside the tree is none. An address under `left:` confirms it, for the repository that holds the file and no other.
  - An address under `left:` is a problem while its repository is still below, and a warning once the default branch pins no commit that lists it.
  - A repository that no commit of the approved tree lists yet is a warning. So is a layer with children of its own and no pinned commit, since what
    leaves its list is not seen.
  - A commit in the index that is not the one of the default branch is compared with it too. A repository that only the latter lists is a warning,
    with `(still below)` when it is, as after a pin that goes back, or on a branch that is behind. It is none under `left:`, nor when it is gone, which is
    the problem above, nor when another pin of the same child in the index lists it. When one of the two cannot be read, or the list in the index is
    wrong, a warning says that nobody can tell. The exit code does not change. Only the checked repository's own pins are compared so; each
    layer below warns for its own.
  - A list of the approved tree that is wrong is a warning that names it, and so is a submodule there with no commit: what left it is not reported. It is
    no error, since the pull request that mends it could not pass otherwise. The `hierarchy.yaml` of the default branch does not count, for it holds no commit.
  - When a pinned commit, the default branch or a part of the tree of now cannot be read, that is an error, and nothing is called gone.
  - This reads the default branch of the checked repository, when it has a child, and each commit that was not read yet, 1,000 at most, within the
    10 minutes of the walks. A commit on a host that is not open is not read.
- **What cannot be checked** below is an error beside the result, one line for each repository, and the others are checked. The limits of a walk hold,
  with three more: 1,000 chains, 100 repositories in one chain, and 64 MiB of data and rules. Of a repository below, the check keeps these, not the
  text. Beside a chain that is too long the others are checked. One layer is read for 2 minutes at most, above the checked repository too.
- **The pins.** Each submodule that is a child of the checked repository is also checked at the commit that the index holds, when it is not that of
  its head. Such a problem or error ends in `(at <commit>, which <layer> pins)`; what the head has too is given once, without it. What a pinned commit
  lists is not followed. A commit in the index with no entry in `.gitmodules` is no submodule, and is not checked. A submodule with no commit in the
  index is a problem. The index is that of `GIT_INDEX_FILE` in the hook of a commit; where that one may belong to another repository, the commits of
  the own index are checked too.
- **A hook of an umbrella** that runs the check on the folder of a submodule MUST unset `GIT_INDEX_FILE` first. The variable names the umbrella's index.
- **Code owners.** A repository with a parent gets a warning when no owner stands behind `.ygg/guardrails/hierarchy.yaml`. The check reads the first
  of `.github/CODEOWNERS`, `CODEOWNERS` and `docs/CODEOWNERS`, as GitHub does, and the last line there that covers the file counts. What the check
  cannot tell gives the warning too: a link or a submodule in one of these places or at its folder, a folder that cannot be opened, a file that is
  tracked and not checked out, one of 3,000,000 bytes or more or with a byte order mark, and, unless a later line covers the file, a line with a `\`,
  with a pattern that is no UTF-8, or that covers the file and has an owner that is no `@<user>`, `@<organisation>/<team>` or address of mail.

## Depends on

- No other component.
- The package `layers`, and so `cmd/layers`, runs `git` and `sh` of the machine, and git runs `ssh` for an address with `ssh`.

## Source

The v0 engineering spec, §1, §2.1, §2.2. When this page and the spec differ, the spec wins.
