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
| New shared objective with no existing root | `work:<uuid>` from `protocol.NewWorkRef`, minted once | the message or step that started it |

For tracing that crosses into OpenTelemetry, also set the CloudEvents
[distributed tracing extension](https://github.com/cloudevents/spec/blob/main/cloudevents/extensions/distributed-tracing.md)
(`traceparent`). Correlation is the business workflow; `traceparent` is the
span tree. They can coexist on one event.

## What it is not

Correlation is not identity or authorization. Choosing a `correlationid`
grants no authority, and a receiver must authenticate and authorize a request
exactly as it would without one.
