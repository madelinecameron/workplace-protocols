package redact

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// checkHidden fails when a secret is still in the text, and never prints it.
func checkHidden(t *testing.T, text, kind string, secrets ...string) {
	t.Helper()
	got, counts := String(text)
	for i, s := range secrets {
		if strings.Contains(got, s) {
			t.Errorf("secret %d of %d is not hidden", i+1, len(secrets))
		}
	}
	if counts[kind] == 0 {
		t.Errorf("counts = %v, want kind %q", counts, kind)
	}
	if again, n := String(got); again != got || len(n) > 0 {
		t.Errorf("a second run changed the text: %v", n)
	}
}

func TestHidesVendorTokens(t *testing.T) {
	for kind, token := range vendorTokens() {
		t.Run(kind, func(t *testing.T) { checkHidden(t, "log: used "+token+" for login", kind, token) })
	}
}

func TestHidesNamedValues(t *testing.T) {
	values := map[string]string{"random": random(32, mixed), "hex": hexOf(20)}
	for label, v := range values {
		for name, c := range map[string]struct{ text, kind string }{
			"env":       {"PORT=80\nMAILBOX_KEY=" + v + "\nMODE=dev", "mailbox_key"},
			"export":    {`export API_KEY="` + v + `"`, "api_key"},
			"json":      {`{"port":80,"access_token":"` + v + `"}`, "access_token"},
			"yaml":      {"port: 80\nsession_secret: " + v + "\n", "session_secret"},
			"camelCase": {`{"litellmKey": "` + v + `"}`, "litellmkey"},
			"table":     {"litellm_key    " + v, "credential"},
			"columns":   {"api_key | " + v, "api_key"},
			"flag":      {"run --api-key " + v + " now", "credential"},
			"header":    {"> Authorization: Bearer " + v, "credential"},
			"url":       {"DATABASE_URL=postgres://app:" + v + "@10.0.0.2:5432/app", "password"},
		} {
			t.Run(name+" "+label, func(t *testing.T) { checkHidden(t, c.text, c.kind, v) })
		}
	}
}

func TestHidesWordPasswords(t *testing.T) {
	v := words()
	for _, text := range []string{
		"API_KEY=" + v, `export API_KEY="` + v + `"`, `{"apiKey": "` + v + `"}`, "db_password: " + v,
		"client_secret: " + v, "passphrase = '" + strings.ReplaceAll(v, "-", "_") + "'",
	} {
		if got, _ := String(text); strings.Contains(got, "river") {
			t.Errorf("not hidden: %s", text)
		}
	}
	for _, text := range []string{"cache_key: build-linux-amd64-main", "api_key: replace-with-your-api-key", "name: maple-river-copper-staple"} {
		if got, _ := String(text); got != text {
			t.Errorf("%q became %q", text, got)
		}
	}
}

func TestHidesPrivateKeys(t *testing.T) {
	key := privateKey(t)
	lines := fullLines(key)
	settings := strings.Split("A=1\nKEY="+key+"Z=2", "\n")
	slices.Sort(settings)
	again := base64.StdEncoding.EncodeToString([]byte(key))
	var wrapped []string
	for chunk := range slices.Chunk([]byte(again), 76) {
		wrapped = append(wrapped, string(chunk))
	}
	cut := key[:700]

	for name, c := range map[string]struct {
		text, kind string
		secrets    []string
	}{
		"whole":              {"KEY=" + key + "PORT=80", "private key", lines},
		"cut off":            {cut, "private key", fullLines(cut)},
		"sorted":             {strings.Join(settings, "\n"), "private key line", lines},
		"sorted, one line":   {strings.Join(settings, " "), "private key line", lines},
		"escaped newlines":   {quoteJSON(t, map[string]string{"app_private_key": key}), "private key", lines},
		"base64 again":       {strings.Join(wrapped, "\n"), "private key", []string{wrapped[1], wrapped[10]}},
		"base64, not folded": {"tls.key: " + again, "private key", []string{again[100:140]}},
	} {
		t.Run(name, func(t *testing.T) { checkHidden(t, c.text, c.kind, c.secrets...) })
	}
}

func TestKeepsTextAroundAPrivateKey(t *testing.T) {
	got, _ := String("before\n" + privateKey(t) + "after")
	if got != "before\n[hidden: private key]\nafter" {
		t.Errorf("got %q", got)
	}
}

func TestLeavesHarmlessTextAlone(t *testing.T) {
	sha, digest := hexOf(20), hexOf(32)
	integrity := base64.StdEncoding.EncodeToString([]byte(random(64, mixed)))
	for name, text := range map[string]string{
		"commit":         "commit " + sha + "\nAuthor: A",
		"named commit":   "GIT_SHA=" + sha,
		"diff index":     "index " + sha[:9] + ".." + sha[9:18] + " 100644",
		"image digest":   "image: ghcr.io/a/b@sha256:" + digest,
		"npm integrity":  `"integrity": "sha512-` + integrity + `"`,
		"go.sum":         "example.com/m v1.2.3 h1:" + integrity[:43] + "=",
		"uuid":           "id: 0f8fad5b-d9cb-469f-a165-70867728950e",
		"cache key":      "cache-key: node-" + digest,
		"file path":      "secret: config/keys/app-2024.json",
		"code":           "token = self.app.token_for(repo)",
		"typed argument": "def f(token: str, password: str) -> None:",
		"env reference":  "API_KEY=${API_KEY} TOKEN=$TOKEN",
		"vault pointer":  "api_key: vault://secret/app/prod/api#api_key",
		"placeholder":    "PASSWORD=changeme",
		"page token":     `{"nextPageToken":"` + random(40, mixed) + `"}`,
		"prose":          "The BEGIN line is -----BEGIN " + "PRIVATE KEY----- and then the key follows.",
		"certificate":    certificate(),
		"empty":          "",
	} {
		t.Run(name, func(t *testing.T) {
			if got, counts := String(text); got != text {
				t.Errorf("changed %v:\n%s", counts, got)
			}
		})
	}
}

func TestFindGivesThePositionOfEachSecret(t *testing.T) {
	a, b := vendorTokens()["github token"], vendorTokens()["aws key"]
	text := "é " + a + " and " + b
	found := Find(text)
	if len(found) != 2 {
		t.Fatalf("found %d secrets, want 2", len(found))
	}
	if text[found[0].Start:found[0].End] != a || text[found[1].Start:found[1].End] != b {
		t.Error("a position does not match its secret")
	}
}

func TestJSONChangesOnlySecretValues(t *testing.T) {
	v := random(32, mixed)
	doc := `{ "z": 1.50, "api_key" : "` + v + `", "a": ["<b>", "TOKEN=` + v + `", null], "text": "caf\u00e9 \"q\"", "n": 12345678901234567890 }`
	want := `{ "z": 1.50, "api_key" : "[hidden: api_key]", "a": ["<b>", "TOKEN=[hidden: token]", null], "text": "caf\u00e9 \"q\"", "n": 12345678901234567890 }`
	got, counts, err := JSON([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("got %s", got)
	}
	if counts.String() != "api_key: 1, token: 1" {
		t.Errorf("counts = %s", counts)
	}
}

func TestJSONReadsEscapedText(t *testing.T) {
	key := privateKey(t)
	got, _, err := JSON([]byte(quoteJSON(t, map[string]any{"out": "a \"b\"\n" + key})))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]string
	if err := json.Unmarshal(got, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["out"] != "a \"b\"\n[hidden: private key]\n" {
		t.Errorf("out = %q", doc["out"])
	}
}

func TestJSONRejectsOtherText(t *testing.T) {
	for _, doc := range []string{"", "plain", `{"a":`, `{"a":1} {"b":2}`} {
		if _, _, err := JSON([]byte(doc)); err == nil {
			t.Errorf("%q should fail", doc)
		}
	}
}

func FuzzString(f *testing.F) {
	f.Add("API_KEY=" + random(20, mixed))
	f.Add("-----BEGIN " + "PRIVATE KEY-----\n" + random(64, mixed))
	f.Add(`"password": "\"`)
	f.Fuzz(func(t *testing.T, s string) {
		end := 0
		for _, m := range Find(s) {
			if m.Start < end || m.End <= m.Start || m.End > len(s) {
				t.Fatalf("bad match %+v in %d bytes", m, len(s))
			}
			end = m.End
		}
		if doc, err := json.Marshal(s); err == nil {
			if out, _, err := JSON(doc); err != nil || !json.Valid(out) {
				t.Fatalf("JSON gave an invalid document: %v", err)
			}
		}
	})
}

func BenchmarkString(b *testing.B) {
	var text strings.Builder
	for i := range 4000 {
		fmt.Fprintf(&text, "%d\tfunc handle(w http.ResponseWriter, r *http.Request) { token := r.Header.Get(\"x\") } // %s\n", i, hexOf(6))
	}
	text.WriteString("API_KEY=" + random(32, mixed))
	b.SetBytes(int64(text.Len()))
	for b.Loop() {
		String(text.String())
	}
}
