# Metric labels

The [`metriclabels`](../metriclabels/metriclabels.go) package checks that
outcome metrics keep a bounded label set, so a counter cannot turn a work
reference, session, address or prompt into one series per value. It is an
engineering-quality advisory for producers: a test you run on your own
samples, not an approval rule or a CI requirement. It does not check whether
a metric reaches the central store.

## Specs

A spec declares one metric family:

```json
{
  "name": "mailbox_work_lookup_total",
  "type": "counter",
  "labels": {
    "mode": ["correlation", "work_ref", "thread", "session"],
    "result": ["hit", "miss", "ambiguous", "error"]
  },
  "max_series": 16
}
```

| Key | Meaning |
|---|---|
| `name` | Exact family name. For a histogram, the base name without `_bucket`, `_sum` or `_count`. |
| `type` | `counter`, `gauge` or `histogram`. |
| `labels` | Each emitter label with its finite list of allowed values. Values are short tokens of letters, digits and `_.+-`. |
| `buckets` | Histogram `le` bounds in increasing order, ending in `+Inf`. |
| `max_series` | The most distinct series one producer instance may emit. |

[`reflection_specs.json`](../metriclabels/reflection_specs.json) holds the
reference specs for `email_reply_compare_total`, `capture_age_open_seconds`
and `mailbox_work_lookup_total`; `metriclabels.ReflectionSpecs()` returns
them.

A spec cannot declare an identifier or content label (`correlationid`,
`work_ref`, `session_id`, `trace_id`, `run_id`, `message_id`, `thread`,
`issue_url`, `account_email`, `prompt`, `query`, `path`, `note_title`,
`memory_id`, `commitment_id` and others in `reserved` in the code), in any
case or with `_`, `-` or `.` separators. Use the values of finite dimensions
such as `source`, `status`, `result` or an explicit account slot
(`account: ["slot1", "slot2"]`) instead. The scraper adds `job`, `instance`,
`machine` and `exported_job`; a spec cannot declare them, and the checker
uses them to tell producer instances apart.

A spec that is empty, invalid or conflicts with another spec of the same name
is reported as `unsupported_spec`, and its samples as `unsupported_family`.
Neither is clean.

## Samples and series

`metriclabels.Check(specs, samples)` takes normalized samples, not exposition
text: a family, its labels and, for a histogram, an optional type (`bucket`,
`sum` or `count`, or the suffix on the family name). It counts each distinct
complete label tuple once per producer instance, whatever the label order or
timestamp. Only samples that pass every label check count.

Each family in the report has two counts. `declared` is the theoretical
product: the allowlist sizes multiplied together, times the bucket count plus
`_sum` and `_count` for a histogram. Four modes times four results is 16.
`emitted` is the most distinct series any one producer emitted. Emitting more
than `max_series` is a `series_cap` finding.

Findings name the rule, the family and the declared label (or the reserved
name a forbidden label matched). They never contain a sample's label values.

Each dimension you add multiplies `declared` by the size of its allowlist. A
two-value account slot on `email_reply_compare_total` takes it from 4 series
to 8 per producer, and a 7-bucket histogram costs 9 series for each tuple of
its other labels.

## Run it

Run the package and its fixture cases:

```sh
go test ./metriclabels
```

[`testdata/cases.json`](../metriclabels/testdata/cases.json) holds the
reference cases. Each case has `specs` (absent means the reference specs),
`samples`, the expected `clean`, `findings` (rule, family, label, count) and
the `families` counts it checks, and `secrets` that must not appear in the
report. `metriclabels_test.go` is the Go consumer.

A producer pins the cases by requiring this module at a fixed version in its
`go.mod` and running the package's tests from the module cache:

```sh
go get github.com/madelinecameron/workplace-protocols@<version>
go test github.com/madelinecameron/workplace-protocols/metriclabels
```

To check its own instrumentation, the producer collects the samples it emits
in a test and passes them to `Check`, as in
[`example_test.go`](../metriclabels/example_test.go):

```go
r := metriclabels.Check(metriclabels.ReflectionSpecs(), samples)
if !r.Clean() {
	t.Errorf("metric labels:\n%s", r)
}
```
