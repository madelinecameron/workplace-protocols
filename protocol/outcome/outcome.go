// Package outcome reduces source observations of work outcomes into one
// deterministic state per measured unit, so a retried delivery, a duplicate
// webhook or a later corrective record does not change what a report counts.
//
// It is an opt-in, in-process helper: Reduce reads only its arguments and
// keeps no state between calls. The caller decides the measurement grain by
// what it passes as NativeRef (the original attempt and target when counting
// release attempts, the promise when measuring a promise), establishes which
// sources are authoritative, and decides whether their evidence is current.
// Reduce never joins units across grains.
//
// Unit fields carry caller data (sources, refs, roots). Use States and Reasons
// as metric labels; never use Unit fields as labels.
package outcome

import (
	"slices"
	"strings"
	"time"

	"github.com/madelinecameron/workplace-protocols/protocol"
)

// State is a normalized outcome.
type State string

// The supported states. Any other Observation.Outcome normalizes to Unknown.
const (
	Proposed  State = "proposed"
	Pending   State = "pending"
	Succeeded State = "succeeded"
	Failed    State = "failed"
	Cancelled State = "cancelled"
	Unknown   State = "unknown"
)

// States lists every State in a fixed order.
var States = [...]State{Proposed, Pending, Succeeded, Failed, Cancelled, Unknown}

// Reason says why an observation or unit was normalized to Unknown.
type Reason string

// The reasons. They are constants and never contain input.
const (
	ReasonUnsupportedState Reason = "unsupported_state"
	ReasonMalformedTime    Reason = "malformed_time"
	ReasonMissingEvidence  Reason = "missing_evidence"
	ReasonConflict         Reason = "conflict"
)

// Observation is one source record about one unit.
type Observation struct {
	Source        string    // system that reported it, e.g. "deploy"
	NativeRef     string    // the unit at the chosen grain, e.g. "deploy:attempt/7/target/eu"
	Outcome       string    // one of the State values; anything else is Unknown
	ObservedAt    time.Time // when the source recorded or delivered it; required
	OccurredAt    time.Time // optional; when the outcome happened at the source
	EvidenceRef   string    // optional; required for Succeeded
	CorrelationID string    // optional root, e.g. "work:<uuid>"; kept exactly
}

// Window bounds a reduction. Zero fields are unbounded.
type Window struct {
	Start time.Time // inclusive, compared with an observation's source time
	End   time.Time // exclusive, compared with an observation's source time
	AsOf  time.Time // observations with ObservedAt after AsOf are ignored
}

// Unit is the reduced state of one (Source, NativeRef) unit.
type Unit struct {
	Source       string
	NativeRef    string
	State        State
	Reasons      []Reason  // why State is Unknown, sorted; nil otherwise
	At           time.Time // source time of the deciding observation, UTC
	EvidenceRef  string    // evidence of the deciding observation
	Roots        []string  // distinct valid correlation ids, sorted
	Observations int       // distinct observations after deduplication
}

// Summary is the result of Reduce.
type Summary struct {
	Received     int           // observations passed in
	Unkeyed      int           // dropped: blank Source or NativeRef
	OutOfWindow  int           // dropped: source time outside [Start, End)
	Late         int           // dropped: ObservedAt after AsOf
	Duplicates   int           // dropped: exact repeats of a kept observation
	Invalid      int           // kept observations normalized to Unknown for a Reason
	InvalidRoots int           // kept observations whose CorrelationID is malformed
	Unlinked     int           // units with no valid root
	Conflicting  int           // units whose latest observations disagree
	Counts       map[State]int // units per State; every State is present
	Units        []Unit        // sorted by Source, then NativeRef
}

// Measured reports whether any unit was measured. A false result means the
// report has no data, not a measured zero.
func (s Summary) Measured() bool { return len(s.Units) > 0 }

// Rate returns the share of units in state st. ok is false when no unit was
// measured, so a zero denominator is never reported as 0%.
func (s Summary) Rate(st State) (rate float64, ok bool) {
	if len(s.Units) == 0 {
		return 0, false
	}
	return float64(s.Counts[st]) / float64(len(s.Units)), true
}

type unitKey struct{ source, nativeRef string }

type obsKey struct {
	unitKey
	evidence string
	state    State
	at       time.Time
}

type normalized struct {
	state    State
	reason   Reason
	at       time.Time
	evidence string
}

type entry struct {
	normalized
	roots       map[string]bool
	invalidRoot bool
}

// Reduce deduplicates and reduces observations into units. It is
// deterministic: input order does not matter, and reducing a batch twice over
// gives the same units and counts.
//
// Exact repeats (same Source, NativeRef, EvidenceRef, normalized state and
// source time) count once; the roots of every repeat are kept. For each unit
// the observation with the latest source time (OccurredAt, else ObservedAt)
// decides the state, so newer corrective evidence supersedes older state and
// stale redeliveries do not. Latest observations that disagree make the unit
// Unknown with ReasonConflict. An observation with a malformed time ranks
// below every well-timed one.
func Reduce(obs []Observation, w Window) Summary {
	s := Summary{Received: len(obs), Counts: map[State]int{}}
	for _, st := range States {
		s.Counts[st] = 0
	}
	kept := map[obsKey]*entry{}
	for _, o := range obs {
		if strings.TrimSpace(o.Source) == "" || strings.TrimSpace(o.NativeRef) == "" {
			s.Unkeyed++
			continue
		}
		if !w.AsOf.IsZero() && o.ObservedAt.After(w.AsOf) {
			s.Late++
			continue
		}
		n := normalize(o)
		if n.reason != ReasonMalformedTime &&
			(!w.Start.IsZero() && n.at.Before(w.Start) || !w.End.IsZero() && !n.at.Before(w.End)) {
			s.OutOfWindow++
			continue
		}
		k := obsKey{unitKey{o.Source, o.NativeRef}, n.evidence, n.state, n.at}
		e, ok := kept[k]
		if ok {
			s.Duplicates++
		} else {
			e = &entry{normalized: n, roots: map[string]bool{}}
			kept[k] = e
		}
		switch {
		case o.CorrelationID == "":
		case protocol.ValidateRef(o.CorrelationID) == nil:
			e.roots[o.CorrelationID] = true
		default:
			e.invalidRoot = true
		}
	}

	byUnit := map[unitKey][]*entry{}
	for k, e := range kept {
		byUnit[k.unitKey] = append(byUnit[k.unitKey], e)
		if e.reason != "" {
			s.Invalid++
		}
		if e.invalidRoot {
			s.InvalidRoots++
		}
	}
	for k, entries := range byUnit {
		u := reduceUnit(k, entries)
		if u.State == Unknown && slices.Contains(u.Reasons, ReasonConflict) {
			s.Conflicting++
		}
		if len(u.Roots) == 0 {
			s.Unlinked++
		}
		s.Counts[u.State]++
		s.Units = append(s.Units, u)
	}
	slices.SortFunc(s.Units, func(a, b Unit) int {
		if c := strings.Compare(a.Source, b.Source); c != 0 {
			return c
		}
		return strings.Compare(a.NativeRef, b.NativeRef)
	})
	return s
}

func reduceUnit(k unitKey, entries []*entry) Unit {
	// Latest well-timed first; ties broken by state, then evidence, so the
	// deciding observation does not depend on input order.
	slices.SortFunc(entries, func(a, b *entry) int {
		if am, bm := a.reason == ReasonMalformedTime, b.reason == ReasonMalformedTime; am != bm {
			if am {
				return 1
			}
			return -1
		}
		if c := b.at.Compare(a.at); c != 0 {
			return c
		}
		if c := strings.Compare(string(a.state), string(b.state)); c != 0 {
			return c
		}
		return strings.Compare(a.evidence, b.evidence)
	})
	top := entries[0]
	u := Unit{Source: k.source, NativeRef: k.nativeRef, State: top.state, At: top.at, EvidenceRef: top.evidence, Observations: len(entries)}
	reasons := map[Reason]bool{}
	if top.reason != "" {
		reasons[top.reason] = true
	}
	roots := map[string]bool{}
	for _, e := range entries {
		for r := range e.roots {
			roots[r] = true
		}
		sameRank := (e.reason == ReasonMalformedTime) == (top.reason == ReasonMalformedTime) && e.at.Equal(top.at)
		if sameRank && e.state != top.state {
			u.State = Unknown
			reasons[ReasonConflict] = true
			if e.reason != "" {
				reasons[e.reason] = true
			}
		}
	}
	if u.State == Unknown && len(reasons) > 0 {
		for r := range reasons {
			u.Reasons = append(u.Reasons, r)
		}
		slices.Sort(u.Reasons)
	}
	for r := range roots {
		u.Roots = append(u.Roots, r)
	}
	slices.Sort(u.Roots)
	return u
}

func normalize(o Observation) normalized {
	n := normalized{state: State(strings.ToLower(strings.TrimSpace(o.Outcome))), evidence: o.EvidenceRef}
	n.at = o.ObservedAt.UTC()
	if !o.OccurredAt.IsZero() {
		n.at = o.OccurredAt.UTC()
	}
	switch {
	case o.ObservedAt.IsZero() || o.OccurredAt.After(o.ObservedAt):
		n.state, n.reason, n.at = Unknown, ReasonMalformedTime, time.Time{}
	case !slices.Contains(States[:], n.state):
		n.state, n.reason = Unknown, ReasonUnsupportedState
	case n.state == Succeeded && strings.TrimSpace(o.EvidenceRef) == "":
		n.state, n.reason = Unknown, ReasonMissingEvidence
	}
	return n
}
