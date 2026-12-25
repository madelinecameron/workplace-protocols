# Correlation

The `protocol` package links records across systems that are owned
separately. It uses the attribute names from the
[CloudEvents correlation extension](https://github.com/cloudevents/spec/blob/main/cloudevents/extensions/correlation.md),
plus one extension attribute of its own.

| Attribute | Source | Meaning |
|---|---|---|
| `correlationid` | CloudEvents correlation extension | The fixed root of a whole workflow. Required. |
| `causationid` | CloudEvents correlation extension | The immediate input that produced this record. |
| `sessionid` | This package | The agent run that handled this hop. |

CloudEvents accepts any non-empty string for these. This package is stricter:
every value must be a namespaced reference, `namespace:value`, such as
`mail:thread/42`. The namespace says which system minted the id, so ids from
different systems cannot collide. `ValidateRef` checks the format and
`schema/v2/correlation.schema.json` describes it as JSON Schema.

### Length limit: bytes and characters

A reference is at most 255 long, but the two checkers count differently.
`ValidateRef` counts UTF-8 bytes (`len(ref) > 255`). The JSON Schema
`maxLength` counts characters (Unicode code points). For ASCII references the
two agree; a reference with multi-byte characters can pass the schema and
still fail `ValidateRef`. A client that wants to be accepted by both should
stay within 255 bytes.

## Compatibility fixtures

[`protocol/testdata/correlation_cases.json`](../protocol/testdata/correlation_cases.json)
is a fixture matrix that clients in other languages can run against their own
parser to agree with this one. Its `cases` array holds objects with:

| Key | Meaning |
|---|---|
| `name` | Stable case name, safe to use as a test name. |
| `input` | The correlation object as it appears on the wire. An absent key is an omitted optional field. |
| `valid` | Whether `Correlation.Validate` accepts `input`. |
| `field` | For invalid cases, the first field rejected, checking in the order `correlationid`, `causationid`, `sessionid`. |

To consume it, decode each `input` into your correlation type and check that
your validator accepts it when `valid` is true and rejects it, naming `field`,
when `valid` is false. For valid cases, also check that every field in `input`
survives decoding, re-encoding and conversion to CloudEvents attributes
unchanged. All samples are ASCII; the 255- and 256-byte cases exercise the
length limit. `protocol/compat_test.go` is the Go consumer.

## Python and TypeScript clients

`clients/python/workplace_protocols.py` and
`clients/typescript/workplace_protocols.ts` are single-file, dependency-free
copies of the Go checks. Copy or import the file directly; there is no package
to install. Both pass the same 26 cases in `correlation_cases.json` as the Go
package.

| Go | Python | TypeScript |
|---|---|---|
| `ValidateRef` | `validate_ref` | `validateRef` |
| `FromAttributes` | `from_attributes` | `fromAttributes` |
| `Correlation.Attributes` | `Correlation.attributes` | `toAttributes` |
| `NewWorkRef` | `new_work_ref` | `newWorkRef` |
| `InheritOrNewWorkRef` | `inherit_or_new` | `inheritOrNew` |

Parsing reads only `correlationid`, `causationid` and `sessionid` and ignores
other keys; serializing writes only those keys and leaves out empty optional
ones. A malformed reference raises `MalformedReferenceError`, whose `field`
names the rejected attribute and whose message leaves out the value. A failure
to generate a UUID raises `WorkRefGenerationError` instead.

```python
import workplace_protocols as wp

c = wp.from_attributes(event_attrs)                 # carry an existing root
root = wp.inherit_or_new(c.correlationid)           # returns it unchanged
new = wp.inherit_or_new(None)                       # a new objective: work:<uuid>
```

```ts
import { fromAttributes, inheritOrNew } from "./workplace_protocols.ts";

const root = inheritOrNew(fromAttributes(attrs).correlationid);
```

The TypeScript file runs directly under Node 22.18 or newer, which strips the
types.

### When to reuse a root

Pass the root you received to `inheritOrNew` / `inherit_or_new` /
`InheritOrNewWorkRef`; it comes back unchanged, whether it is a `work:`,
`mail:` or `operator:` reference. Pass nothing (an empty string in Go) only
when you are deliberately starting a new objective. A malformed root is an
error, not a reason to mint: fix or drop the input rather than starting a
second root for the same work.

### From the shell

The Python file is also a command. It takes one explicit argument and reads
nothing from the environment:

```sh
python3 clients/python/workplace_protocols.py new
# work:7c0e5a4e-3b9d-4f1a-9c2e-5d8b1f6a2c47
python3 clients/python/workplace_protocols.py check mail:thread/42
# mail:thread/42
```

On success it prints only the reference. An invalid reference exits 1 with a
message that does not repeat the input; a usage error exits 2.

## Using it with CloudEvents

`Correlation.Attributes` returns the attributes to set on an event, and
`FromAttributes` reads them back:

```go
c := protocol.Correlation{CorrelationID: "mail:thread/42", CausationID: "mail:message/7"}
for name, value := range c.Attributes() {
	event.SetExtension(name, value)
}
```

A system that does not use CloudEvents can embed `Correlation` as a JSON
object; it marshals to the same attribute names.

## Mapping

| Record | `correlationid` | `causationid` |
|---|---|---|
| Message in a threaded mailbox | `mail:thread/<thread_id>` | `mail:message/<in_reply_to>` when replying |
| Model call made while handling a message | the message's thread | the message |
| Scheduled job | `<job>:run/<run_id>` | the step that triggered the call |
| New shared objective with no existing root | `work:<uuid>` from `protocol.NewWorkRef` (or `InheritOrNewWorkRef("")`), minted once | the message or step that started it |

The [work identity](#work-identity) section below walks through these cases
as wire examples.

For tracing that crosses into OpenTelemetry, also set the CloudEvents
[distributed tracing extension](https://github.com/cloudevents/spec/blob/main/cloudevents/extensions/distributed-tracing.md)
(`traceparent`). Correlation is the business workflow; `traceparent` is the
span tree. They can coexist on one event.

## Work identity

One objective keeps one root for its whole life. A handoff adds no new
identifier: it reuses the root and names its immediate cause. The three
attributes answer three questions ([`types.go`](../protocol/types.go)):

| Attribute | Question | Value |
|---|---|---|
| `correlationid` | Which objective is this part of? | The stable root of the objective. It never changes while the objective lives. |
| `causationid` | What record produced this one? | The immediate prior record, when it is known. Leave it out otherwise. |
| `sessionid` | Which run is handling it? | The current agent run, when one is available. |

### The root is required only when the object is present

A correlation object must carry its root. [`Validate`](../protocol/validate.go)
and the [v2 schema](../protocol/schema/v2/correlation.schema.json) both reject
this, because `correlationid` is missing:

```json
{"causationid": "mail:message/7"}
```

An ordinary message does not need a correlation object at all. This
CloudEvent carries no correlation attributes and is delivered as usual:

```json
{
  "specversion": "1.0",
  "type": "mail.message.sent",
  "source": "mail",
  "id": "message-9"
}
```

`FromAttributes` returns an error for attributes with no `correlationid`, so
call it only when the event has one.

### A new objective

A request that starts a new objective with no existing root mints one
`work:<uuid>` with `protocol.NewWorkRef` and carries it from then on. The
message that asked for the work is the cause:

```json
{
  "correlationid": "work:7c0e5a4e-3b9d-4f1a-9c2e-5d8b1f6a2c47",
  "causationid": "mail:message/101",
  "sessionid": "session:a1b2c3d4"
}
```

### A handoff to another session

When the work passes to another session, the root stays. Only the immediate
cause and the session change:

```json
{
  "correlationid": "work:7c0e5a4e-3b9d-4f1a-9c2e-5d8b1f6a2c47",
  "causationid": "mail:message/102",
  "sessionid": "session:e5f6a7b8"
}
```

### An unrelated request in the same session

A session can handle more than one objective. An unrelated request gets its
own root even though `sessionid` is the same:

```json
{
  "correlationid": "work:d2a94f80-6c1b-4e7d-8a35-0f9e2b7c1d63",
  "causationid": "mail:message/103",
  "sessionid": "session:e5f6a7b8"
}
```

### Existing roots

If the system that started the objective already has an id for it, that id
is the root; do not mint a `work:` reference beside it. A mail thread and an
Operator problem are both legitimate roots:

```json
{"correlationid": "mail:thread/42", "causationid": "mail:message/7"}
```

```json
{"correlationid": "operator:482", "sessionid": "session:a1b2c3d4"}
```

Operator numbers each attempt at a problem as an action, such as
`operator:482/2`. That action id stays inside Operator, and records about the
problem keep `operator:482` as their root.

### One issue, several objectives

An issue can be relevant to several independent objectives. Link it from each
one, as the immediate cause where an issue event started the step, and leave
each root as it is:

```json
{"correlationid": "work:7c0e5a4e-3b9d-4f1a-9c2e-5d8b1f6a2c47", "causationid": "github:example/app#7"}
```

```json
{"correlationid": "operator:482", "causationid": "github:example/app#7"}
```

The issue does not become the root of either objective. Likewise a launch id,
a trace id (`traceparent`) or a ticket number links to an objective; it does
not replace or start a root.

### Statuses, retries and resumes

A status update, a retry or a resumed run belongs to the same objective, so it
keeps the known root. A retry or resume names its own immediate cause and, if
it runs in a new session, its own `sessionid`.

### Missing joins

When a record arrives without a correlation, or its cause is unknown, deliver
it as usual. Do not block it, and do not guess a root or a `causationid` to
fill the gap. Leave the unknown attribute out.

## Measuring outcomes

How a report reads the outcome of correlated work from several services,
without adding fields or identifiers, is in [outcomes.md](outcomes.md).

The opt-in [`protocol/outcome`](../protocol/outcome/outcome.go) package
reduces source observations into one state per unit, so a retried delivery or
a later correction does not change what a report counts. `outcome.Reduce`
takes a slice of `Observation` and a `Window` and returns a `Summary` with
sorted units, counts per state and separate counts for unkeyed, late,
out-of-window, duplicate, invalid, unlinked and conflicting data. See the
runnable example in
[`example_test.go`](../protocol/outcome/example_test.go).

- **Grain.** `NativeRef` is the unit you count: the original attempt and
  target when counting release attempts, the promise when measuring a promise.
  Reduce never joins units across grains. A unit keeps every valid distinct
  `correlationid` it was seen with, unchanged.
- **Latest wins.** The observation with the latest `OccurredAt` (else
  `ObservedAt`) decides the state. Observations that tie on time but disagree
  give `unknown` with the `conflict` reason.
- **Unknown.** An unsupported state, a malformed time, or `succeeded` without
  an `EvidenceRef` becomes `unknown` with a fixed reason.
- **Window.** `Start` and `End` select observations by source time,
  `[Start, End)` in UTC. `AsOf` drops observations received after it.
- **Empty versus zero.** `Summary.Measured` is false when no unit was
  measured, and `Summary.Rate` then reports `ok == false`.

You decide which sources are authoritative and whether their evidence is
current; Reduce only reads its arguments. Use `State` and `Reason` values as
metric labels, never unit fields such as refs or roots.

[metric-labels.md](metric-labels.md) shows how to check that a family's
labels stay finite.

## What it is not

Correlation is not identity or authorization. Choosing a `correlationid`
grants no authority, and a receiver must authenticate and authorize a request
exactly as it would without one.
