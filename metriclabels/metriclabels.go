// Package metriclabels checks metric samples against bounded label contracts,
// so outcome instrumentation cannot turn identifiers or free text into
// unbounded series.
//
// A Spec declares one metric family: its exact name, a finite allowlist of
// values for each label, histogram bucket bounds and the most series one
// producer instance may emit. Check reads normalized samples (family, labels,
// optional sample type), never raw exposition text, and returns a Report of
// findings and per-family series counts. Findings name the rule and the
// declared family or label; they never contain a sample's label values.
//
// The checker is advisory: it is a test helper for producers, not a gate.
package metriclabels

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Rule names the check a Finding comes from.
type Rule string

// The rules Check reports.
const (
	// UnsupportedSpec: the spec is empty, invalid or conflicts with another
	// spec of the same name. Its samples are reported as UnsupportedFamily.
	UnsupportedSpec Rule = "unsupported_spec"
	// UnsupportedFamily: no valid spec covers the sample's family.
	UnsupportedFamily Rule = "unsupported_family"
	// ForbiddenLabel: the sample carries an identifier or content label.
	ForbiddenLabel Rule = "forbidden_label"
	// UnknownLabel: the sample carries a label its spec does not declare.
	UnknownLabel Rule = "unknown_label"
	// MissingLabel: the sample lacks a declared label.
	MissingLabel Rule = "missing_label"
	// UnexpectedValue: a declared label has a value outside its allowlist.
	UnexpectedValue Rule = "unexpected_value"
	// UnexpectedBucket: a histogram le value is not a declared bound.
	UnexpectedBucket Rule = "unexpected_bucket"
	// InvalidSampleType: the sample type does not fit the spec's type.
	InvalidSampleType Rule = "invalid_sample_type"
	// SeriesCap: a producer instance emitted more series than MaxSeries.
	SeriesCap Rule = "series_cap"
)

// Metric types a Spec can declare.
const (
	Counter   = "counter"
	Gauge     = "gauge"
	Histogram = "histogram"
)

// ScrapeLabels are added by the scraper, not the emitter. A spec cannot
// declare them; Check uses their values only to tell producer instances apart.
var ScrapeLabels = []string{"job", "instance", "machine", "exported_job"}

// reserved holds identifier and content label names, normalized. No spec can
// declare them and no sample may carry them.
var reserved = []string{
	"correlationid", "causationid", "workref", "session", "sessionid",
	"traceid", "spanid", "runid", "messageid", "message", "thread", "threadid",
	"issue", "issueurl", "url", "uri", "email", "accountemail", "address",
	"prompt", "query", "path", "notetitle", "title", "memory", "memoryid",
	"commitment", "commitmentid", "id", "uuid", "user", "userid", "text",
	"content", "body", "subject",
}

// Spec declares the bounded label contract for one metric family.
type Spec struct {
	// Name is the exact family name. For a histogram it is the base name;
	// samples use the _bucket, _sum and _count series.
	Name string `json:"name"`
	// Type is counter, gauge or histogram.
	Type string `json:"type"`
	// Labels maps each emitter label to its finite allowlist of values.
	Labels map[string][]string `json:"labels,omitempty"`
	// Buckets are a histogram's le bounds in increasing order, ending in +Inf.
	Buckets []string `json:"buckets,omitempty"`
	// MaxSeries is the most distinct series one producer instance may emit.
	MaxSeries int `json:"max_series"`
}

// Sample is one normalized metric sample.
type Sample struct {
	Family string `json:"family"`
	// Type is optional. For a histogram it is bucket, sum or count; it may be
	// left empty when Family carries the _bucket, _sum or _count suffix.
	Type   string            `json:"type,omitempty"`
	Labels map[string]string `json:"labels"`
	// Timestamp is accepted and ignored: a series is counted once however
	// many times it is sampled.
	Timestamp int64 `json:"timestamp,omitempty"`
}

// Finding is one rule violation. Count is how many samples, specs or
// producer instances hit it.
type Finding struct {
	Rule   Rule   `json:"rule"`
	Family string `json:"family,omitempty"`
	Label  string `json:"label,omitempty"`
	Detail string `json:"detail,omitempty"`
	Count  int    `json:"count"`
}

func (f Finding) String() string {
	s := string(f.Rule)
	if f.Family != "" {
		s += " family=" + f.Family
	}
	if f.Label != "" {
		s += " label=" + f.Label
	}
	if f.Detail != "" {
		s += ": " + f.Detail
	}
	return fmt.Sprintf("%s (x%d)", s, f.Count)
}

// FamilyReport gives the series counts for one valid spec.
type FamilyReport struct {
	Family string `json:"family"`
	// Declared is the theoretical series count per producer: the product of
	// the allowlist sizes, times the bucket count plus sum and count for a
	// histogram.
	Declared  int `json:"declared"`
	MaxSeries int `json:"max_series"`
	// Emitted is the largest number of distinct valid series any one
	// producer instance emitted.
	Emitted   int `json:"emitted"`
	Producers int `json:"producers"`
}

// Report is the result of Check.
type Report struct {
	Families []FamilyReport `json:"families"`
	Findings []Finding      `json:"findings"`
}

// Clean reports whether Check found nothing. An unsupported spec or family is
// a finding, so it is never clean.
func (r Report) Clean() bool { return len(r.Findings) == 0 }

func (r Report) String() string {
	var b strings.Builder
	for _, f := range r.Families {
		fmt.Fprintf(&b, "family %s: emitted %d of max %d (declared %d, producers %d)\n",
			f.Family, f.Emitted, f.MaxSeries, f.Declared, f.Producers)
	}
	for _, f := range r.Findings {
		b.WriteString(f.String())
		b.WriteByte('\n')
	}
	return b.String()
}

//go:embed reflection_specs.json
var reflectionSpecs []byte

// ReflectionSpecs returns the reference specs for the reflection families.
func ReflectionSpecs() []Spec {
	var specs []Spec
	if err := json.Unmarshal(reflectionSpecs, &specs); err != nil {
		panic(err)
	}
	return specs
}

var (
	metricName = regexp.MustCompile(`^[a-zA-Z_:][a-zA-Z0-9_:]*$`)
	labelName  = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
	// labelValue keeps allowlists to short tokens: no spaces, @, / or other
	// characters of free text, addresses or URLs.
	labelValue = regexp.MustCompile(`^[A-Za-z0-9_.+-]{1,64}$`)
)

// normalize folds case and common separators so session_id, Session-ID and
// sessionId compare equal.
func normalize(name string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '_', '-', '.', ' ', ':':
			return -1
		}
		return r
	}, strings.ToLower(name))
}

func reservedName(name string) (string, bool) {
	n := normalize(name)
	return n, slices.Contains(reserved, n)
}

func scrapeName(name string) bool {
	n := normalize(name)
	return slices.ContainsFunc(ScrapeLabels, func(s string) bool { return normalize(s) == n })
}

// family is a validated spec.
type family struct {
	spec     Spec
	bounds   []float64
	declared int
	producer map[string]map[string]struct{}
}

func validate(s Spec) (*family, string, string) {
	if s.Name == "" {
		return nil, "", "name is empty"
	}
	if !metricName.MatchString(s.Name) {
		return nil, "", "name is not a valid metric name"
	}
	switch s.Type {
	case Counter, Gauge, Histogram:
	default:
		return nil, "", "type must be counter, gauge or histogram"
	}
	if s.MaxSeries < 1 {
		return nil, "", "max_series must be at least 1"
	}
	declared := 1
	for _, name := range sortedKeys(s.Labels) {
		if !labelName.MatchString(name) {
			return nil, "", "a label name is not a valid label name"
		}
		if canon, ok := reservedName(name); ok {
			return nil, canon, "label is reserved for identifiers or content"
		}
		if scrapeName(name) || name == "le" {
			return nil, name, "label is added by the scraper or histogram"
		}
		values := s.Labels[name]
		if len(values) == 0 {
			return nil, name, "label has no allowed values"
		}
		seen := map[string]bool{}
		for _, v := range values {
			if !labelValue.MatchString(v) {
				return nil, name, "an allowed value is not a short token"
			}
			if seen[v] {
				return nil, name, "an allowed value is repeated"
			}
			seen[v] = true
		}
		var ok bool
		if declared, ok = mul(declared, len(values)); !ok {
			return nil, "", "declared series count overflows"
		}
	}
	f := &family{spec: s, producer: map[string]map[string]struct{}{}}
	if s.Type != Histogram {
		if len(s.Buckets) > 0 {
			return nil, "", "only a histogram has buckets"
		}
		f.declared = declared
		return f, "", ""
	}
	if len(s.Buckets) == 0 || s.Buckets[len(s.Buckets)-1] != "+Inf" {
		return nil, "le", "buckets must end in +Inf"
	}
	for i, b := range s.Buckets {
		v, err := strconv.ParseFloat(b, 64)
		if err != nil || math.IsNaN(v) || (math.IsInf(v, 1) && i != len(s.Buckets)-1) {
			return nil, "le", "a bucket is not a number"
		}
		if i > 0 && v <= f.bounds[i-1] {
			return nil, "le", "buckets must increase"
		}
		f.bounds = append(f.bounds, v)
	}
	var ok bool
	if f.declared, ok = mul(declared, len(s.Buckets)+2); !ok {
		return nil, "", "declared series count overflows"
	}
	return f, "", ""
}

func mul(a, b int) (int, bool) {
	if b != 0 && a > math.MaxInt/b {
		return 0, false
	}
	return a * b, true
}

// canonical returns s with label values sorted, so two declarations that
// differ only in allowlist order compare equal.
func canonical(s Spec) string {
	c := s
	c.Labels = map[string][]string{}
	for k, v := range s.Labels {
		c.Labels[k] = slices.Sorted(slices.Values(v))
	}
	b, _ := json.Marshal(c)
	return string(b)
}

type collector map[Finding]int

func (c collector) add(r Rule, fam, label, detail string) {
	c[Finding{Rule: r, Family: fam, Label: label, Detail: detail}]++
}

// Check validates specs, then checks each sample against the spec for its
// family and counts distinct series per producer instance.
func Check(specs []Spec, samples []Sample) Report {
	found := collector{}
	families := map[string]*family{}
	names := map[string]bool{} // declared names, valid or not
	byName := map[string][]Spec{}
	for _, s := range specs {
		byName[s.Name] = append(byName[s.Name], s)
	}
	for _, name := range sortedKeys(byName) {
		group := byName[name]
		f, label, detail := validate(group[0])
		if f != nil {
			for _, other := range group[1:] {
				if canonical(other) != canonical(group[0]) {
					f, detail = nil, "conflicting declarations share this name"
				}
			}
		}
		if f == nil {
			fam := ""
			if name != "" && metricName.MatchString(name) {
				fam = name
				names[name] = true
			}
			found.add(UnsupportedSpec, fam, label, detail)
			continue
		}
		families[name] = f
		names[name] = true
	}

	for _, s := range samples {
		f, typ := lookup(families, s)
		if f == nil {
			fam := ""
			if names[s.Family] {
				fam = s.Family
			}
			found.add(UnsupportedFamily, fam, "", "")
			continue
		}
		checkSample(f, typ, s, found)
	}

	var r Report
	for _, name := range sortedKeys(families) {
		f := families[name]
		fr := FamilyReport{Family: name, Declared: f.declared, MaxSeries: f.spec.MaxSeries, Producers: len(f.producer)}
		over := 0
		for _, series := range f.producer {
			fr.Emitted = max(fr.Emitted, len(series))
			if len(series) > f.spec.MaxSeries {
				over++
			}
		}
		if over > 0 {
			found[Finding{Rule: SeriesCap, Family: name,
				Detail: fmt.Sprintf("a producer emitted %d series, max %d", fr.Emitted, f.spec.MaxSeries)}] = over
		}
		r.Families = append(r.Families, fr)
	}
	for f, n := range found {
		f.Count = n
		r.Findings = append(r.Findings, f)
	}
	sort.Slice(r.Findings, func(i, j int) bool {
		a, b := r.Findings[i], r.Findings[j]
		if a.Family != b.Family {
			return a.Family < b.Family
		}
		if a.Rule != b.Rule {
			return a.Rule < b.Rule
		}
		if a.Label != b.Label {
			return a.Label < b.Label
		}
		return a.Detail < b.Detail
	})
	return r
}

// lookup finds the spec for a sample and its effective sample type.
func lookup(families map[string]*family, s Sample) (*family, string) {
	if f := families[s.Family]; f != nil {
		return f, s.Type
	}
	if s.Type != "" {
		return nil, ""
	}
	for _, suffix := range []string{"bucket", "sum", "count"} {
		base, ok := strings.CutSuffix(s.Family, "_"+suffix)
		if f := families[base]; ok && f != nil && f.spec.Type == Histogram {
			return f, suffix
		}
	}
	return nil, ""
}

func checkSample(f *family, typ string, s Sample, found collector) {
	name := f.spec.Name
	hist := f.spec.Type == Histogram
	switch {
	case hist && (typ == "bucket" || typ == "sum" || typ == "count"):
	case !hist && (typ == "" || typ == f.spec.Type):
		typ = ""
	default:
		found.add(InvalidSampleType, name, "", "")
		return
	}

	ok := true
	key := []string{typ}
	var producer []string
	for _, l := range ScrapeLabels {
		producer = append(producer, s.Labels[l])
	}
	for _, l := range sortedKeys(s.Labels) {
		v := s.Labels[l]
		if slices.Contains(ScrapeLabels, l) {
			continue
		}
		if canon, bad := reservedName(l); bad {
			found.add(ForbiddenLabel, name, canon, "")
			ok = false
			continue
		}
		if l == "le" && typ == "bucket" {
			b, err := strconv.ParseFloat(v, 64)
			i := slices.Index(f.bounds, b)
			if err != nil || i < 0 {
				found.add(UnexpectedBucket, name, "le", "")
				ok = false
				continue
			}
			key = append(key, "le="+f.spec.Buckets[i])
			continue
		}
		allowed, declared := f.spec.Labels[l]
		if !declared {
			label := ""
			if l == "le" {
				label = "le"
			}
			found.add(UnknownLabel, name, label, "")
			ok = false
			continue
		}
		if !slices.Contains(allowed, v) {
			found.add(UnexpectedValue, name, l, "")
			ok = false
			continue
		}
		key = append(key, l+"="+v)
	}
	for _, l := range sortedKeys(f.spec.Labels) {
		if _, has := s.Labels[l]; !has {
			found.add(MissingLabel, name, l, "")
			ok = false
		}
	}
	if _, has := s.Labels["le"]; typ == "bucket" && !has {
		found.add(MissingLabel, name, "le", "")
		ok = false
	}
	if !ok {
		return
	}
	pk := strings.Join(producer, "\x00")
	if f.producer[pk] == nil {
		f.producer[pk] = map[string]struct{}{}
	}
	f.producer[pk][strings.Join(key, "\x00")] = struct{}{}
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
