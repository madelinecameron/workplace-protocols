// Package redact hides secrets in text. Every tool that stores, sends or shows
// text uses it, so that a secret hidden in one place is hidden in all of them.
//
// A secret becomes "[hidden: <kind>]". Running the package on its own output
// changes nothing.
package redact

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
)

// Version goes up with every rule change. A caller that keeps redacted text
// stores it, and scans that text again when it changes.
const Version = 5

// Category enables extra masking in addition to the secret rules.
type Category uint8

const Email Category = 1

// Profile is an immutable choice of extra rules. Its zero value hides secrets.
type Profile struct{ email bool }

// With selects extra rules for one caller. Secret detection is always on.
func With(categories ...Category) Profile {
	return Profile{email: slices.Contains(categories, Email)}
}

// Counts is how many matches were hidden, by kind.
type Counts map[string]int

func (c Counts) add(other Counts) {
	for kind, n := range other {
		c[kind] += n
	}
}

// String lists the counts by kind, such as "github token: 2, jwt: 1".
func (c Counts) String() string {
	var b bytes.Buffer
	for i, kind := range slices.Sorted(maps.Keys(c)) {
		if i > 0 {
			b.WriteString(", ")
		}
		n, _ := json.Marshal(c[kind])
		b.WriteString(kind + ": " + string(n))
	}
	return b.String()
}

// Match is where a match is in a text. It never holds the value.
type Match struct {
	Kind       string
	Start, End int
}

// String returns s with every secret hidden.
func String(s string) (string, Counts) { return Profile{}.String(s) }

// String applies secret detection and the selected extra rules.
func (p Profile) String(s string) (string, Counts) {
	matches := p.Find(s)
	counts := Counts{}
	if len(matches) == 0 {
		return s, counts
	}
	var b strings.Builder
	at := 0
	for _, m := range matches {
		b.WriteString(s[at:m.Start])
		b.WriteString("[hidden: " + m.Kind + "]")
		counts[m.Kind]++
		at = m.End
	}
	b.WriteString(s[at:])
	return b.String(), counts
}

// Find returns every secret in s, in order and without overlaps.
func Find(s string) []Match { return Profile{}.Find(s) }

// Find applies secret detection and the selected extra rules.
func (p Profile) Find(s string) []Match {
	var found []Match
	for _, rule := range rules {
		found = append(found, rule(s)...)
	}
	if p.email {
		found = appendEmails(found, s)
	}
	if len(found) < 2 {
		return found
	}
	slices.SortStableFunc(found, func(a, b Match) int { return a.Start - b.Start })
	merged := found[:1]
	for _, m := range found[1:] {
		last := &merged[len(merged)-1]
		if m.Start >= last.End {
			merged = append(merged, m)
			continue
		}
		if m.Kind != "email" && (last.Kind == "email" || m.End-m.Start > last.End-last.Start) {
			last.Kind = m.Kind
		}
		last.End = max(last.End, m.End)
	}
	return merged
}

// JSON hides secrets in every string value of a JSON document. Keys, numbers,
// key order and spacing stay as they are. The name of a value counts: a random
// value under "api_key" is hidden, as it would be in a config file.
func JSON(doc []byte) ([]byte, Counts, error) { return Profile{}.JSON(doc) }

// JSON applies secret detection and the selected extra rules.
func (p Profile) JSON(doc []byte) ([]byte, Counts, error) {
	if !json.Valid(doc) {
		return nil, nil, errors.New("not a JSON document")
	}
	counts := Counts{}
	var out bytes.Buffer
	key := ""
	at := 0
	for i := 0; i < len(doc); i++ {
		switch doc[i] {
		case '[', '{', ',', ']', '}':
			key = ""
			continue
		case '"':
		default:
			continue
		}
		end := i + 1
		for doc[end] != '"' {
			if doc[end] == '\\' {
				end++
			}
			end++
		}
		end++
		if isKey(doc[end:]) {
			if err := json.Unmarshal(doc[i:end], &key); err != nil {
				return nil, nil, err
			}
			i = end - 1
			continue
		}
		var value string
		if err := json.Unmarshal(doc[i:end], &value); err != nil {
			return nil, nil, err
		}
		hidden, n := p.String(value)
		if value != "" && !strings.HasPrefix(value, "[hidden:") {
			switch strings.ToLower(key) {
			case "cookie", "set-cookie", "session_cookie", "auth_cookie":
				hidden, n = "[hidden: cookie]", Counts{"cookie": 1}
			}
		}
		// A partial address match must never bypass whole-field secret detection.
		if (len(n) == 0 || n["email"] > 0) && key != "" && isSecretName(key) && isSecretValue(key, ":", value, true) {
			kind := strings.ToLower(key)
			hidden, n = "[hidden: "+kind+"]", Counts{kind: 1}
		}
		if len(n) > 0 {
			counts.add(n)
			out.Write(doc[at:i])
			enc := json.NewEncoder(&out)
			enc.SetEscapeHTML(false)
			if err := enc.Encode(hidden); err != nil {
				return nil, nil, err
			}
			out.Truncate(out.Len() - 1)
			at = end
		}
		i = end - 1
	}
	if at == 0 {
		return doc, counts, nil
	}
	out.Write(doc[at:])
	return out.Bytes(), counts, nil
}

func isKey(rest []byte) bool {
	rest = bytes.TrimLeft(rest, " \t\r\n")
	return len(rest) > 0 && rest[0] == ':'
}
