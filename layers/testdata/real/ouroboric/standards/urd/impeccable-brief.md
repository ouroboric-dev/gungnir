---
title: Impeccable judging brief
status: accepted
date: 2026-12-13
version: 5
related: [impeccable.md]
style: agent-facing
---

# Brief for an Impeccable {{kind}}

You are judging a build. Your session starts in `build/`, the build's folder. The judging folder is its parent,
and you work in the judging folder only.

## What to do

Run Impeccable's `{{kind}}` on the build, the folder your session starts in. Judge this scope:

{{scope}}

## What is served

- The build: {{build}}
- The fixture: {{fixture}}

Each state below is served at its own URL. Each line gives the state's name, its URL, its origin, the localStorage
key and the JSON value to set under that key.

<!-- The meta comment: the judging script removes it, with the front matter, before any judge reads the brief.
The script fills in this template and writes it as `brief.md` in the judging folder. A placeholder is written
{{name}}. The fixed text is the same for every judge. The script writes {{states}} as one line per state: the name,
the URL (the brief carries {{url:<state>}} until serve.sh writes the real one), the origin (the brief carries
{{origin:<state>}} until serve.sh writes it), the key `ygg-graph-seen:<run id>`, and its JSON value (the brief
carries {{visit:<state>}} until serve.sh writes it). The template's version goes into judging.yaml as `brief`.
Version 2 moved this explanation, once a paragraph the judge saw, into this comment. Version 3 says where the session
starts (`build/`) and that the judging folder is its parent. Version 4 says how to set the value: from the state's
origin, in the tab that loads the URL, again before every load (the page writes the key itself when it is hidden),
and lets the judge read Impeccable's own skill files. Version 5 says where the report is written
(`build/.impeccable/{{kind}}/`, as Impeccable does) and that it names no absolute path. -->

{{states}}

For each state: in a new tab, open the state's origin (`http://127.0.0.1:<port>/`, which answers 404), set the value
there, then load the URL in that tab. Set it again before every load, in every tab: the page rewrites it when hidden.
Do not set anything else.

## Rules

- Read nothing outside the judging folder. That means no memory, no `.impeccable/` history, and no other checkout.
  The one exception is Impeccable's own skill files, which running Impeccable reads.
- The assessors set the scores. Do not choose a score to match a number you expect.
- Write the report in Impeccable's own format, in `build/.impeccable/{{kind}}/`, under the file name that
  Impeccable's own storage command gives. Write it nowhere else. That folder holds no history for you to read: you
  only write your report there.
- Name no absolute path in the report: no scratchpad path, and none that starts with the judging folder. Paths
  relative to `build/` are fine. Say what a screenshot shows, not where it is.
- Do not open a Since Last Run comparison.
