package outcome

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func at(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }

const (
	rootA = "work:7c0e5a4e-3b9d-4f1a-9c2e-5d8b1f6a2c47"
	rootB = "work:0b6f1d2e-8a4c-4e9b-b1d3-2f5a7c9e0d18"
)

// unitStates is the comparable shape of a Summary used by most cases.
type unitState struct {
	Ref     string
	State   State
	Reasons []Reason
	Roots   []string
	Obs     int
}

func states(s Summary) []unitState {
	var out []unitState
	for _, u := range s.Units {
		out = append(out, unitState{u.NativeRef, u.State, u.Reasons, u.Roots, u.Observations})
	}
	return out
}

func TestReduce(t *testing.T) {
	cases := []struct {
		name  string
		obs   []Observation
		w     Window
		want  []unitState
		check func(t *testing.T, s Summary)
	}{
		{
			name: "retried delivery counts once",
			obs: []Observation{
				{Source: "deploy", NativeRef: "deploy:attempt/1", Outcome: "succeeded", ObservedAt: at(1), OccurredAt: at(0), EvidenceRef: "ci:run/9", CorrelationID: rootA},
				{Source: "deploy", NativeRef: "deploy:attempt/1", Outcome: "succeeded", ObservedAt: at(5), OccurredAt: at(0), EvidenceRef: "ci:run/9", CorrelationID: rootA},
			},
			want: []unitState{{"deploy:attempt/1", Succeeded, nil, []string{rootA}, 1}},
			check: func(t *testing.T, s Summary) {
				if s.Duplicates != 1 || s.Counts[Succeeded] != 1 {
					t.Errorf("duplicates %d succeeded %d, want 1 1", s.Duplicates, s.Counts[Succeeded])
				}
			},
		},
		{
			name: "promise grain: failed attempt then later verified success",
			obs: []Observation{
				{Source: "tracker", NativeRef: "promise:ship-login", Outcome: "failed", ObservedAt: at(1), CorrelationID: rootA},
				{Source: "tracker", NativeRef: "promise:ship-login", Outcome: "succeeded", ObservedAt: at(30), EvidenceRef: "ci:run/10", CorrelationID: rootA},
			},
			want: []unitState{{"promise:ship-login", Succeeded, nil, []string{rootA}, 2}},
		},
		{
			name: "attempt grain keeps separate attempts",
			obs: []Observation{
				{Source: "deploy", NativeRef: "deploy:attempt/1/target/eu", Outcome: "failed", ObservedAt: at(1), CorrelationID: rootA},
				{Source: "deploy", NativeRef: "deploy:attempt/2/target/eu", Outcome: "succeeded", ObservedAt: at(30), EvidenceRef: "ci:run/10", CorrelationID: rootA},
			},
			want: []unitState{
				{"deploy:attempt/1/target/eu", Failed, nil, []string{rootA}, 1},
				{"deploy:attempt/2/target/eu", Succeeded, nil, []string{rootA}, 1},
			},
		},
		{
			name: "distinct targets of one attempt are distinct units",
			obs: []Observation{
				{Source: "deploy", NativeRef: "deploy:attempt/1/target/eu", Outcome: "succeeded", ObservedAt: at(1), EvidenceRef: "ci:run/9"},
				{Source: "deploy", NativeRef: "deploy:attempt/1/target/us", Outcome: "failed", ObservedAt: at(1)},
			},
			want: []unitState{
				{"deploy:attempt/1/target/eu", Succeeded, nil, nil, 1},
				{"deploy:attempt/1/target/us", Failed, nil, nil, 1},
			},
			check: func(t *testing.T, s Summary) {
				if s.Unlinked != 2 {
					t.Errorf("unlinked %d, want 2", s.Unlinked)
				}
			},
		},
		{
			name: "two work roots share one revision: one release, both roots",
			obs: []Observation{
				{Source: "deploy", NativeRef: "git:rev/abc123", Outcome: "succeeded", ObservedAt: at(2), OccurredAt: at(1), EvidenceRef: "ci:run/9", CorrelationID: rootB},
				{Source: "deploy", NativeRef: "git:rev/abc123", Outcome: "succeeded", ObservedAt: at(3), OccurredAt: at(1), EvidenceRef: "ci:run/9", CorrelationID: rootA},
			},
			want: []unitState{{"git:rev/abc123", Succeeded, nil, []string{rootB, rootA}, 1}},
			check: func(t *testing.T, s Summary) {
				if s.Counts[Succeeded] != 1 {
					t.Errorf("succeeded %d, want 1", s.Counts[Succeeded])
				}
			},
		},
		{
			name: "equal-time contradiction is unknown",
			obs: []Observation{
				{Source: "deploy", NativeRef: "deploy:attempt/1", Outcome: "succeeded", ObservedAt: at(1), EvidenceRef: "ci:run/9"},
				{Source: "deploy", NativeRef: "deploy:attempt/1", Outcome: "failed", ObservedAt: at(1)},
			},
			want: []unitState{{"deploy:attempt/1", Unknown, []Reason{ReasonConflict}, nil, 2}},
			check: func(t *testing.T, s Summary) {
				if s.Conflicting != 1 {
					t.Errorf("conflicting %d, want 1", s.Conflicting)
				}
			},
		},
		{
			name: "stale redelivery does not override newer state",
			obs: []Observation{
				{Source: "deploy", NativeRef: "deploy:attempt/1", Outcome: "succeeded", ObservedAt: at(11), OccurredAt: at(10), EvidenceRef: "ci:run/9"},
				{Source: "deploy", NativeRef: "deploy:attempt/1", Outcome: "pending", ObservedAt: at(60), OccurredAt: at(5)},
			},
			want: []unitState{{"deploy:attempt/1", Succeeded, nil, nil, 2}},
		},
		{
			name: "newer correction supersedes success",
			obs: []Observation{
				{Source: "deploy", NativeRef: "deploy:attempt/1", Outcome: "succeeded", ObservedAt: at(10), EvidenceRef: "ci:run/9"},
				{Source: "deploy", NativeRef: "deploy:attempt/1", Outcome: "failed", ObservedAt: at(20), EvidenceRef: "ci:run/9/rollback"},
			},
			want: []unitState{{"deploy:attempt/1", Failed, nil, nil, 2}},
		},
		{
			name: "evidence received after the cutoff is ignored",
			obs: []Observation{
				{Source: "deploy", NativeRef: "deploy:attempt/1", Outcome: "pending", ObservedAt: at(1)},
				{Source: "deploy", NativeRef: "deploy:attempt/1", Outcome: "succeeded", ObservedAt: at(90), OccurredAt: at(2), EvidenceRef: "ci:run/9"},
			},
			w:    Window{AsOf: at(60)},
			want: []unitState{{"deploy:attempt/1", Pending, nil, nil, 1}},
			check: func(t *testing.T, s Summary) {
				if s.Late != 1 {
					t.Errorf("late %d, want 1", s.Late)
				}
			},
		},
		{
			name: "future occurred_at is a malformed time",
			obs: []Observation{
				{Source: "deploy", NativeRef: "deploy:attempt/1", Outcome: "succeeded", ObservedAt: at(1), OccurredAt: at(120), EvidenceRef: "ci:run/9"},
			},
			want: []unitState{{"deploy:attempt/1", Unknown, []Reason{ReasonMalformedTime}, nil, 1}},
		},
		{
			name: "malformed time ranks below a well-timed observation",
			obs: []Observation{
				{Source: "deploy", NativeRef: "deploy:attempt/1", Outcome: "failed"},
				{Source: "deploy", NativeRef: "deploy:attempt/1", Outcome: "pending", ObservedAt: at(1)},
			},
			want: []unitState{{"deploy:attempt/1", Pending, nil, nil, 2}},
			check: func(t *testing.T, s Summary) {
				if s.Invalid != 1 {
					t.Errorf("invalid %d, want 1", s.Invalid)
				}
			},
		},
		{
			name: "malformed state",
			obs: []Observation{
				{Source: "deploy", NativeRef: "deploy:attempt/1", Outcome: "shipped!!", ObservedAt: at(1)},
				{Source: "deploy", NativeRef: "deploy:attempt/2", Outcome: " Failed ", ObservedAt: at(1)},
			},
			want: []unitState{
				{"deploy:attempt/1", Unknown, []Reason{ReasonUnsupportedState}, nil, 1},
				{"deploy:attempt/2", Failed, nil, nil, 1},
			},
		},
		{
			name: "success without evidence is unknown",
			obs: []Observation{
				{Source: "deploy", NativeRef: "deploy:attempt/1", Outcome: "succeeded", ObservedAt: at(1)},
			},
			want: []unitState{{"deploy:attempt/1", Unknown, []Reason{ReasonMissingEvidence}, nil, 1}},
		},
		{
			name: "invalid root keeps the unit",
			obs: []Observation{
				{Source: "deploy", NativeRef: "deploy:attempt/1", Outcome: "failed", ObservedAt: at(1), CorrelationID: "not a ref"},
				{Source: "deploy", NativeRef: "deploy:attempt/1", Outcome: "failed", ObservedAt: at(1), CorrelationID: rootA},
			},
			want: []unitState{{"deploy:attempt/1", Failed, nil, []string{rootA}, 1}},
			check: func(t *testing.T, s Summary) {
				if s.InvalidRoots != 1 || s.Unlinked != 0 {
					t.Errorf("invalid roots %d unlinked %d, want 1 0", s.InvalidRoots, s.Unlinked)
				}
			},
		},
		{
			name: "unkeyed observations are counted separately",
			obs: []Observation{
				{Source: " ", NativeRef: "deploy:attempt/1", Outcome: "failed", ObservedAt: at(1)},
				{Source: "deploy", NativeRef: "", Outcome: "failed", ObservedAt: at(1)},
			},
			check: func(t *testing.T, s Summary) {
				if s.Unkeyed != 2 || s.Measured() {
					t.Errorf("unkeyed %d measured %v, want 2 false", s.Unkeyed, s.Measured())
				}
			},
		},
		{
			name: "second independent promise",
			obs: []Observation{
				{Source: "tracker", NativeRef: "promise:ship-login", Outcome: "succeeded", ObservedAt: at(1), EvidenceRef: "ci:run/9", CorrelationID: rootA},
				{Source: "tracker", NativeRef: "promise:ship-billing", Outcome: "pending", ObservedAt: at(1), CorrelationID: rootA},
			},
			want: []unitState{
				{"promise:ship-billing", Pending, nil, []string{rootA}, 1},
				{"promise:ship-login", Succeeded, nil, []string{rootA}, 1},
			},
		},
		{
			name: "day boundaries are [start, end)",
			obs: []Observation{
				{Source: "deploy", NativeRef: "deploy:attempt/start", Outcome: "failed", ObservedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)},
				{Source: "deploy", NativeRef: "deploy:attempt/last", Outcome: "failed", ObservedAt: time.Date(2026, 12, 1, 23, 59, 59, 999999999, time.UTC)},
				{Source: "deploy", NativeRef: "deploy:attempt/next", Outcome: "failed", ObservedAt: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)},
				{Source: "deploy", NativeRef: "deploy:attempt/prev", Outcome: "failed", ObservedAt: time.Date(2026, 11, 30, 23, 59, 59, 0, time.UTC)},
				// 01:00 in UTC+2 is 23:00 UTC on Nov 30: outside.
				{Source: "deploy", NativeRef: "deploy:attempt/zone", Outcome: "failed", ObservedAt: time.Date(2026, 12, 1, 1, 0, 0, 0, time.FixedZone("x", 2*3600))},
			},
			w: Window{Start: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), End: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)},
			want: []unitState{
				{"deploy:attempt/last", Failed, nil, nil, 1},
				{"deploy:attempt/start", Failed, nil, nil, 1},
			},
			check: func(t *testing.T, s Summary) {
				if s.OutOfWindow != 3 {
					t.Errorf("out of window %d, want 3", s.OutOfWindow)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := Reduce(tc.obs, tc.w)
			if got := states(s); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("units\n got %+v\nwant %+v", got, tc.want)
			}
			if tc.check != nil {
				tc.check(t, s)
			}

			// Any input order gives the same summary.
			r := rand.New(rand.NewPCG(1, 2))
			for range 20 {
				shuffled := slices.Clone(tc.obs)
				r.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
				if got := Reduce(shuffled, tc.w); !reflect.DeepEqual(got, s) {
					t.Fatalf("order changed the result:\n got %+v\nwant %+v", got, s)
				}
			}

			// Reapplying the identical batch leaves aggregate outcomes unchanged.
			twice := Reduce(append(slices.Clone(tc.obs), tc.obs...), tc.w)
			if !reflect.DeepEqual(twice.Units, s.Units) || !reflect.DeepEqual(twice.Counts, s.Counts) ||
				twice.Invalid != s.Invalid || twice.InvalidRoots != s.InvalidRoots ||
				twice.Unlinked != s.Unlinked || twice.Conflicting != s.Conflicting {
				t.Fatalf("reapplying the batch changed the result:\n got %+v\nwant %+v", twice, s)
			}
		})
	}
}

func TestEmptyIsNotMeasuredZero(t *testing.T) {
	empty := Reduce(nil, Window{})
	if empty.Measured() || empty.Received != 0 {
		t.Fatalf("empty input: measured %v received %d", empty.Measured(), empty.Received)
	}
	if _, ok := empty.Rate(Succeeded); ok {
		t.Fatal("Rate on empty input reported ok")
	}
	for _, st := range States {
		if v, ok := empty.Counts[st]; !ok || v != 0 {
			t.Errorf("Counts[%s] = %d, %v; want 0, true", st, v, ok)
		}
	}

	zero := Reduce([]Observation{{Source: "deploy", NativeRef: "deploy:attempt/1", Outcome: "failed", ObservedAt: at(1)}}, Window{})
	rate, ok := zero.Rate(Succeeded)
	if !zero.Measured() || !ok || rate != 0 {
		t.Fatalf("measured zero: measured %v rate %v ok %v", zero.Measured(), rate, ok)
	}
}

func TestReasonsHoldNoInput(t *testing.T) {
	s := Reduce([]Observation{{Source: "deploy", NativeRef: "deploy:attempt/1", Outcome: "user@example.com https://x", ObservedAt: at(1)}}, Window{})
	for _, r := range s.Units[0].Reasons {
		if r != ReasonUnsupportedState {
			t.Fatalf("reason %q is not a bounded constant", r)
		}
	}
	if s.Units[0].State != Unknown {
		t.Fatalf("state %q, want unknown", s.Units[0].State)
	}
}
