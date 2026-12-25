package protocol

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// This file checks the examples in testdata/outcome_cases.json against the
// reading rules in docs/outcomes.md. The reading code lives here, in a test,
// because the convention adds no API to the package.

var (
	outcomes      = []string{"proposed", "pending", "succeeded", "failed", "cancelled", "unknown"}
	reviewSignals = []string{"approved", "corrected", "rejected"}
)

type observation struct {
	Source        string `json:"source"`
	NativeRef     string `json:"native_ref"`
	NativeState   string `json:"native_state"`
	Outcome       string `json:"outcome"`
	ObservedAt    string `json:"observed_at"`
	OccurredAt    string `json:"occurred_at"`
	EvidenceRef   string `json:"evidence_ref"`
	CorrelationID string `json:"correlationid"`
	CausationID   string `json:"causationid"`
	SessionID     string `json:"sessionid"`
	Review        string `json:"review"`
	Synthetic     bool   `json:"synthetic"`
}

type unitKey struct{ Source, NativeRef string }

type unitReading struct {
	Source    string   `json:"source"`
	NativeRef string   `json:"native_ref"`
	Outcome   string   `json:"outcome"`
	Roots     []string `json:"roots"`
	Evidence  int      `json:"evidence"`
	firstSeen time.Time
	synthetic bool
}

type cohort struct {
	Day               string         `json:"day"`
	Denominator       int            `json:"denominator"`
	Outcomes          map[string]int `json:"outcomes"`
	Unrooted          int            `json:"unrooted"`
	SyntheticExcluded int            `json:"synthetic_excluded"`
}

type outcomeCase struct {
	Name         string        `json:"name"`
	Covers       []string      `json:"covers"`
	StaleBefore  string        `json:"stale_before"`
	Observations []observation `json:"observations"`
	Expected     []unitReading `json:"expected"`
	Cohort       *cohort       `json:"cohort"`
}

type share struct {
	Denominator int `json:"denominator"`
	Succeeded   int `json:"succeeded"`
}

type outcomeFixture struct {
	Version   string        `json:"version"`
	Cases     []outcomeCase `json:"cases"`
	Malformed []struct {
		Name        string      `json:"name"`
		Field       string      `json:"field"`
		Observation observation `json:"observation"`
	} `json:"malformed"`
	Measurements []struct {
		Name     string `json:"name"`
		Before   *share `json:"before"`
		After    share  `json:"after"`
		Expected string `json:"expected"`
	} `json:"measurements"`
}

func loadOutcomeFixture(t *testing.T) outcomeFixture {
	t.Helper()
	data, err := os.ReadFile("testdata/outcome_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var f outcomeFixture
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	if f.Version != Version {
		t.Fatalf("fixture version = %q, want %q", f.Version, Version)
	}
	return f
}

// fieldError names the observation field that failed.
type fieldError struct{ field string }

func (e fieldError) Error() string { return "malformed " + e.field }

func parseUTC(s string) (time.Time, bool) {
	ts, err := time.Parse(time.RFC3339, s)
	return ts, err == nil && strings.HasSuffix(s, "Z")
}

// validate checks the projection fields of o. Correlation fields are optional
// context and are not checked here; see roots.
func (o observation) validate() error {
	switch {
	case !namespacePattern.MatchString(o.Source):
		return fieldError{"source"}
	case ValidateRef(o.NativeRef) != nil:
		return fieldError{"native_ref"}
	case o.NativeState == "":
		return fieldError{"native_state"}
	case !slices.Contains(outcomes, o.Outcome):
		return fieldError{"outcome"}
	case ValidateRef(o.EvidenceRef) != nil:
		return fieldError{"evidence_ref"}
	case o.Review != "" && !slices.Contains(reviewSignals, o.Review):
		return fieldError{"review"}
	}
	if _, ok := parseUTC(o.ObservedAt); !ok {
		return fieldError{"observed_at"}
	}
	if _, ok := parseUTC(o.OccurredAt); o.OccurredAt != "" && !ok {
		return fieldError{"occurred_at"}
	}
	return nil
}

// root returns the observation's correlationid when its correlation is
// present and valid. Missing or malformed context gives no root.
func (o observation) root() string {
	c := Correlation{CorrelationID: o.CorrelationID, CausationID: o.CausationID, SessionID: o.SessionID}
	if c == (Correlation{}) || c.Validate() != nil {
		return ""
	}
	return c.CorrelationID
}

// read applies the rules in docs/outcomes.md, "Reading a unit".
func read(obs []observation, staleBefore time.Time) map[unitKey]*unitReading {
	units := map[unitKey][]observation{}
	for _, o := range obs {
		k := unitKey{o.Source, o.NativeRef}
		if !slices.Contains(units[k], o) {
			units[k] = append(units[k], o)
		}
	}
	readings := map[unitKey]*unitReading{}
	for k, list := range units {
		r := &unitReading{Source: k.Source, NativeRef: k.NativeRef, Roots: []string{}, Evidence: len(list)}
		var newest time.Time
		latest := map[string]bool{}
		for _, o := range list {
			at, _ := parseUTC(o.ObservedAt)
			if r.firstSeen.IsZero() || at.Before(r.firstSeen) {
				r.firstSeen = at
			}
			if at.After(newest) {
				newest, latest = at, map[string]bool{}
			}
			if at.Equal(newest) {
				latest[o.Outcome] = true
			}
			if root := o.root(); root != "" && !slices.Contains(r.Roots, root) {
				r.Roots = append(r.Roots, root)
			}
			r.synthetic = r.synthetic || o.Synthetic
		}
		slices.Sort(r.Roots)
		switch {
		case len(latest) != 1, newest.Before(staleBefore):
			r.Outcome = "unknown"
		default:
			for outcome := range latest {
				r.Outcome = outcome
			}
		}
		readings[k] = r
	}
	return readings
}

func dailyCohort(readings map[unitKey]*unitReading, day string) cohort {
	c := cohort{Day: day, Outcomes: map[string]int{}}
	for _, r := range readings {
		if r.firstSeen.Format(time.DateOnly) != day {
			continue
		}
		if r.synthetic {
			c.SyntheticExcluded++
			continue
		}
		c.Denominator++
		c.Outcomes[r.Outcome]++
		if len(r.Roots) == 0 {
			c.Unrooted++
		}
	}
	return c
}

func TestOutcomeCases(t *testing.T) {
	for _, tc := range loadOutcomeFixture(t).Cases {
		t.Run(tc.Name, func(t *testing.T) {
			for i, o := range tc.Observations {
				if err := o.validate(); err != nil {
					t.Fatalf("observation %d: %v", i, err)
				}
			}
			var staleBefore time.Time
			if tc.StaleBefore != "" {
				var ok bool
				if staleBefore, ok = parseUTC(tc.StaleBefore); !ok {
					t.Fatalf("stale_before %q is not RFC3339 UTC", tc.StaleBefore)
				}
			}
			got := read(tc.Observations, staleBefore)
			// Arrival order must not change the reading.
			reversed := slices.Clone(tc.Observations)
			slices.Reverse(reversed)
			if back := read(reversed, staleBefore); !sameReadings(got, back) {
				t.Fatal("reading depends on arrival order")
			}
			if len(got) != len(tc.Expected) {
				t.Fatalf("got %d units, want %d", len(got), len(tc.Expected))
			}
			for _, want := range tc.Expected {
				r := got[unitKey{want.Source, want.NativeRef}]
				if r == nil {
					t.Fatalf("no unit %s %s", want.Source, want.NativeRef)
				}
				if r.Outcome != want.Outcome || !slices.Equal(r.Roots, want.Roots) || r.Evidence != want.Evidence {
					t.Errorf("%s: got %s roots=%v evidence=%d, want %s roots=%v evidence=%d",
						want.NativeRef, r.Outcome, r.Roots, r.Evidence, want.Outcome, want.Roots, want.Evidence)
				}
			}
			if tc.Cohort != nil {
				c := dailyCohort(got, tc.Cohort.Day)
				want := *tc.Cohort
				if c.Denominator != want.Denominator || !maps.Equal(c.Outcomes, want.Outcomes) ||
					c.Unrooted != want.Unrooted || c.SyntheticExcluded != want.SyntheticExcluded {
					t.Errorf("cohort = %+v, want %+v", c, want)
				}
			}
		})
	}
}

func sameReadings(a, b map[unitKey]*unitReading) bool {
	return maps.EqualFunc(a, b, func(x, y *unitReading) bool {
		return x.Outcome == y.Outcome && slices.Equal(x.Roots, y.Roots) && x.Evidence == y.Evidence
	})
}

// TestOutcomeCasesCoverTheConvention keeps the fixture complete: every
// outcome and every situation the convention names has an example.
func TestOutcomeCasesCoverTheConvention(t *testing.T) {
	f := loadOutcomeFixture(t)
	covered := map[string]bool{}
	resolved := map[string]bool{}
	for _, tc := range f.Cases {
		for _, c := range tc.Covers {
			covered[c] = true
		}
		for _, e := range tc.Expected {
			resolved[e.Outcome] = true
		}
	}
	required := append(slices.Clone(outcomes),
		"retry", "two_promises", "many_to_many", "late_receipt", "regression", "stale_success",
		"unverified_approval", "review_signals", "contradictory_evidence", "exact_duplicate",
		"legacy_without_context", "malformed_context", "daily_cohort", "synthetic_excluded")
	for _, name := range required {
		if !covered[name] {
			t.Errorf("no case covers %q", name)
		}
	}
	for _, o := range outcomes {
		if !resolved[o] {
			t.Errorf("no unit resolves to %q", o)
		}
	}
}

func TestOutcomeMalformedObservations(t *testing.T) {
	f := loadOutcomeFixture(t)
	if len(f.Malformed) == 0 {
		t.Fatal("fixture has no malformed observations")
	}
	for _, tc := range f.Malformed {
		t.Run(tc.Name, func(t *testing.T) {
			var fe fieldError
			if err := tc.Observation.validate(); !errors.As(err, &fe) || fe.field != tc.Field {
				t.Fatalf("validate() = %v, want malformed %s", err, tc.Field)
			}
		})
	}
}

func TestOutcomeMeasurements(t *testing.T) {
	for _, m := range loadOutcomeFixture(t).Measurements {
		t.Run(m.Name, func(t *testing.T) {
			got := "not_improved"
			switch {
			case m.Before == nil || m.Before.Denominator == 0:
				got = "no_baseline"
			case m.After.Denominator > 0 && m.After.Succeeded*m.Before.Denominator > m.Before.Succeeded*m.After.Denominator:
				got = "improved"
			}
			if got != m.Expected {
				t.Fatalf("got %s, want %s", got, m.Expected)
			}
		})
	}
}
