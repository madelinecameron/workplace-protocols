package metriclabels

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// fixtureCase is one entry of testdata/cases.json. Specs is nil when the case
// uses ReflectionSpecs. Families lists only the families the case checks.
type fixtureCase struct {
	Name     string         `json:"name"`
	Specs    *[]Spec        `json:"specs"`
	Samples  []Sample       `json:"samples"`
	Clean    bool           `json:"clean"`
	Findings []Finding      `json:"findings"`
	Families []FamilyReport `json:"families"`
	Secrets  []string       `json:"secrets"`
}

func loadCases(t *testing.T) []fixtureCase {
	t.Helper()
	data, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Cases []fixtureCase `json:"cases"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Cases) == 0 {
		t.Fatal("fixture has no cases")
	}
	return doc.Cases
}

func TestFixtureCases(t *testing.T) {
	for _, tc := range loadCases(t) {
		t.Run(tc.Name, func(t *testing.T) {
			specs := ReflectionSpecs()
			if tc.Specs != nil {
				specs = *tc.Specs
			}
			r := Check(specs, tc.Samples)
			if r.Clean() != tc.Clean {
				t.Errorf("Clean() = %v, want %v\n%s", r.Clean(), tc.Clean, r)
			}
			got := make([]Finding, len(r.Findings))
			for i, f := range r.Findings {
				f.Detail = ""
				got[i] = f
			}
			if !slices.Equal(got, tc.Findings) {
				t.Errorf("findings:\n got %v\nwant %v", got, tc.Findings)
			}
			for _, want := range tc.Families {
				i := slices.IndexFunc(r.Families, func(f FamilyReport) bool { return f.Family == want.Family })
				if i < 0 || r.Families[i] != want {
					t.Errorf("family %s: got %+v, want %+v", want.Family, r.Families, want)
				}
			}
			assertNoSecrets(t, r, tc.Secrets)
		})
	}
}

func assertNoSecrets(t *testing.T, r Report, secrets []string) {
	t.Helper()
	text := r.String()
	js, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range secrets {
		if strings.Contains(text, s) || strings.Contains(string(js), s) {
			t.Errorf("report contains a sample value:\n%s", text)
		}
	}
}

func TestReflectionSpecsAreValid(t *testing.T) {
	r := Check(ReflectionSpecs(), nil)
	if !r.Clean() || len(r.Families) != 3 {
		t.Fatalf("reference specs: %s", r)
	}
}

func TestLongValueNotEchoed(t *testing.T) {
	long := "x" + strings.Repeat("secret@example.invalid/", 50000)
	samples := []Sample{
		{Family: "email_reply_compare_total", Labels: map[string]string{"result": long}},
		{Family: "email_reply_compare_total", Labels: map[string]string{"result": "same", "prompt": long}},
		{Family: "capture_age_open_seconds", Type: "bucket", Labels: map[string]string{"source": "todoist", "le": long}},
	}
	r := Check(ReflectionSpecs(), samples)
	want := []Rule{UnexpectedBucket, ForbiddenLabel, UnexpectedValue}
	var got []Rule
	for _, f := range r.Findings {
		got = append(got, f.Rule)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("rules = %v, want %v", got, want)
	}
	assertNoSecrets(t, r, []string{"secret", "example.invalid"})
	if len(r.String()) > 1000 {
		t.Fatalf("report is %d bytes", len(r.String()))
	}
}

func TestUnknownFamilyNameNotEchoed(t *testing.T) {
	name := "user_someone_example_invalid_total"
	r := Check(ReflectionSpecs(), []Sample{{Family: name, Labels: map[string]string{}}})
	if r.Clean() {
		t.Fatal("unsupported family reported clean")
	}
	assertNoSecrets(t, r, []string{name})
}

func TestReservedNameVariants(t *testing.T) {
	for _, name := range []string{"session_id", "SessionId", "SESSION-ID", "session.id", "Work_Ref", "workRef", "Correlation_ID", "ISSUE_URL", "accountEmail", "noteTitle", "Commitment-ID"} {
		if _, ok := reservedName(name); !ok {
			t.Errorf("%s is not reserved", name)
		}
	}
	for _, name := range []string{"source", "status", "result", "mode", "account", "le"} {
		if _, ok := reservedName(name); ok {
			t.Errorf("%s is reserved", name)
		}
	}
}

// Declared and emitted counts are separate: a producer that emits a subset of
// the declared product reports only what it emitted.
func TestDeclaredVersusEmitted(t *testing.T) {
	r := Check(ReflectionSpecs(), []Sample{
		{Family: "mailbox_work_lookup_total", Labels: map[string]string{"mode": "thread", "result": "hit"}},
		{Family: "mailbox_work_lookup_total", Labels: map[string]string{"mode": "thread", "result": "miss"}},
	})
	want := FamilyReport{Family: "mailbox_work_lookup_total", Declared: 16, MaxSeries: 16, Emitted: 2, Producers: 1}
	if r.Families[2] != want {
		t.Fatalf("got %+v, want %+v", r.Families[2], want)
	}
}
