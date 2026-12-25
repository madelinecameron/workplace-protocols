# Outcomes and evidence

This is how a report reads the outcome of work recorded by several services,
so that two reports that compare the same work count it the same way. It is a
reading convention on top of [correlation](protocol.md): it adds no
identifier, event stream, field or producer requirement, and the v2 schema is
unchanged. A reader can adopt it on its own; removing it changes no service.

The worked examples are in
[`protocol/testdata/outcome_cases.json`](../protocol/testdata/outcome_cases.json),
and [`protocol/outcome_test.go`](../protocol/outcome_test.go) checks them with
the existing validators.

## Observations

A reader projects the records it already has into observations. The
projection is read-only and private to the reader; nothing is written back to
the source.

| Field | Required | Meaning |
|---|---|---|
| `source` | yes | The system that holds the unit, as a namespace: `operator`, `github`, `deploy`, `hermes`, `mail`. |
| `native_ref` | yes | The unit's own id in that system, as a namespaced reference (`github:example/app#21`). `source` and `native_ref` together identify the unit being evaluated. |
| `native_state` | yes | The state as the source records it (`merged`, `rolled_back`, `cancelled`). Kept as is, never rewritten. |
| `outcome` | yes | The normalized outcome below. |
| `observed_at` | yes | When the source recorded this evidence, RFC3339 in UTC (`2026-12-02T09:00:00Z`). |
| `occurred_at` | no | When the thing itself happened, if the source says so, RFC3339 in UTC. |
| `evidence_ref` | yes | A reference to the original record that shows the state, such as a comment, a watch result or a receipt. |
| `correlationid`, `causationid`, `sessionid` | no | Copied from the record when it carries them, unchanged. |
| `review` | no | A review signal: `approved`, `corrected` or `rejected`. |
| `synthetic` | no | `true` for a test, canary or fixture run. |

References stay opaque: a reader compares them for equality and does not parse
them. A unit has no outcome id of its own. Roots are the existing ones, such as
`work:<uuid>`, `operator:482` or `mail:thread/42`; the reader does not rewrite
or mint them.

## Outcomes

| Outcome | Means |
|---|---|
| `proposed` | Suggested only. Nobody has accepted it. |
| `pending` | Accepted or in flight, with no result yet. |
| `succeeded` | The stated scope was verified. |
| `failed` | There is affirmative evidence of failure. |
| `cancelled` | Intentionally ended before it finished. |
| `unknown` | The evidence is missing, stale, ambiguous or inaccessible. |

`approved`, `corrected` and `rejected` are review signals, not outcomes. They
sit beside the outcome in `review`. An approved plan is `pending`: approval
does not establish execution. A corrected result can still be `succeeded`; the
signal records that a person had to fix it. A rejected proposal is
`cancelled`.

Evidence establishes only its own scope. An approved plan does not establish
execution, a merged PR does not establish deployment, and a delivery receipt
does not establish that the delivered thing was useful. Each of those is a
separate unit with its own evidence.

## Objective, promise and attempt

- An **objective** is what someone asked for. Its root is the
  `correlationid`.
- A **promise** is one unit that the objective commits to: an issue, a
  commitment in a message, a release. A request with two promises can have one
  `succeeded` and one `pending`.
- An **attempt** is one try at a promise: a Hermes run, a deploy, an Operator
  action. A retry is a new attempt on the same root, with the earlier attempt as
  its `causationid`. The failed attempt stays visible as `failed` after the
  retry succeeds.

One unit can belong to several roots, and one root to several units. A shared
deployment that ships work for two objectives is one unit with two roots, and
counts once at release grain.

## Reading a unit

For each unit (`source`, `native_ref`):

1. Drop exact duplicate observations; they count once.
2. Order by `observed_at`, the source's evidence time, not by the order the
   observations arrived. A receipt that arrives late does not win over newer
   evidence.
3. The newest evidence decides. A newer regression reopens a succeeded unit as
   `failed`.
4. If the newest observations disagree with each other at the same time, the
   unit is `unknown` until newer evidence resolves it.
5. If the report asks about the present and declares a freshness cutoff, a unit
   whose newest evidence is older than the cutoff is `unknown`, even if that
   evidence was a success.

## Daily cohorts

A unit belongs to the UTC day of its earliest observation. A cohort's
denominator is the number of units in that day, counted once each, excluding
synthetic runs. Report the count per outcome, including `unknown`, and the
number of units with no root as unresolved coverage. A record with no
correlation or with a malformed optional context is still an observation: it
is counted with no root, not blocked, and not given a guessed root.

A before/after comparison needs both sides measured the same way. With no
before cohort, report the after cohort alone as having no baseline; it is not
an improvement. With both, compare the share of `succeeded` units; the
`measurements` in the fixture show one of each.

## Boundaries

- **Explicit feedback.** Only an explicit signal from the person served, such
  as a `corrected` review or a reply saying it helped, establishes usefulness.
  Silence is not success.
- **Owner visibility.** Observations hold private references and are shown to
  the owner, not published. Metric labels carry only `source`, `outcome`,
  `review` and the cohort day; never raw content, account addresses,
  identifiers, free text or URLs.
- **Paid calls.** A reader classifies from records that already exist. It does
  not make a paid call, such as a model call, to decide an outcome; evidence it
  cannot read without one is `unknown`.

## Mapping

| Record | `source` | `native_ref` | Root | Native state → outcome |
|---|---|---|---|---|
| Operator action | `operator` | `operator:<problem>/<action>` | `operator:<problem>` | proposed → `proposed`; approved or running → `pending`; verified → `succeeded`; failed → `failed`; cancelled → `cancelled` |
| Factory issue | `github` | `github:<owner>/<repo>#<n>` | the objective's existing root | open with a claim or PR → `pending`; closed with its acceptance checks verified → `succeeded`; closed as not planned → `cancelled` |
| Deploy attempt | `deploy` | `deploy:<id>` | each root it ships | queued → `pending`; ok with watch passed → `succeeded`; failed or rolled_back → `failed`; watch inconclusive → `unknown` |
| Hermes job | `hermes` | `hermes:run/<run_id>` | the root it ran for | running → `pending`; ok → `succeeded`; failed → `failed`; unreadable → `unknown` |
| Explicit commitment | `mail` | `mail:message/<id>` that made it | `mail:thread/<id>` or the objective's root | offered → `proposed`; accepted → `pending`; then the outcome of the unit that delivers it |
