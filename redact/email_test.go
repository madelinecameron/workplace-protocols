package redact

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEmailMatches(t *testing.T) {
	const hidden = "[hidden: email]"
	profile := With(Email)
	for _, addr := range []string{
		"a@b.co", "user+shop@example.com", "firstname.lastname+tag@mx.example.co.uk",
		"USER_2@MAIL.EXAMPLE.ORG", "o'neil@example.org", "o’neil@example.org", "first‐last@example.org", "first‑last@example.org", "first-last@test-area.example",
		"a%b@example.org", "customer/ops@example.org", "müller@münchen.de", "δοκιμή@παράδειγμα.ελ", "用户@例子.公司",
		"alias@xn--bcher-kva.example", "local@example.xn--p1ai", "123@123.example",
		"a@" + strings.Repeat("x", 63) + ".test", `"first last"@example.com`,
	} {
		t.Run(addr, func(t *testing.T) {
			for _, frame := range [][2]string{{"", ""}, {"✉ < ", " >"}, {"mailto:", "?subject=test"}, {"(", ")."}, {"‘", "’"}, {"“", "”"}, {"to=", " status=401"}, {"'", "'"}, {"\t", "\r\n"}, {"[", "]"}, {"<", ">,"}} {
				prefix, suffix := frame[0], frame[1]
				input := prefix + addr + suffix
				out, counts := profile.String(input)
				if out != prefix+hidden+suffix || counts.String() != "email: 1" {
					t.Errorf("input %q got %q counts %v", input, out, counts)
				}
				matches := profile.Find(input)
				if len(matches) != 1 || matches[0] != (Match{"email", len(prefix), len(prefix) + len(addr)}) {
					t.Errorf("wrong spans for %q: %v", input, matches)
				}
			}
		})
	}
}

func TestEmailLookalikes(t *testing.T) {
	for _, s := range []string{
		"", "@", "name@", "@example.org", "a@@example.org", "a@b@example.org", "a@example.org@foo.test",
		"first..last@example.org", ".user@example.org", "name.@example.org", "user@localhost", "a@.example.org",
		"a@bad..org", "a@bad-.org", "a@-bad.org", "a@bad_host.org", "a@domain.c", "a@x.123", "a@x.2cf",
		"a@" + strings.Repeat("z", 64) + ".com", "a@" + strings.Repeat("example.", 32) + "org",
		"guest@127.0.0.1", "ssh user@192.0.2.1", "root@build-node:~$", "git@example.com:org/repo",
		"ssh://git@github.com/owner/repo.git", "git@github.com:org/repo.git", "icon@2x.png", "assets/Logo@3X.WEBP", "logo@1x.svg",
		"react@18.3.1", "@org/module@v1.2.3", "github.com/example/mod@v1.2.3-rc1",
		"notify @ops.team", "@media screen", "SELECT @@server.version", "[hidden: email]",
		"name [at] example.org", "request_id=123456 status=403", "mailto: user @example.com",
	} {
		out, counts := With(Email).String(s)
		if out != s || len(counts) > 0 {
			t.Errorf("false positive %q -> %q", s, out)
		}
	}
}

func TestEmailOptInAndIdempotence(t *testing.T) {
	input := "user@example.com,me@2x.example; git@example.com: delivery failed."
	if out, n := String(input); out != input || len(n) != 0 || len(Find(input)) != 0 {
		t.Fatal("default changed")
	}
	p := With(Email, Email)
	out, n := p.String(input)
	if out != "[hidden: email],[hidden: email]; [hidden: email]: delivery failed." || n.String() != "email: 3" {
		t.Fatal(out, n)
	}
	if twice, n := p.String(out); twice != out || len(n) > 0 {
		t.Fatal(twice, n)
	}
}

func TestEmailPreservesSecretCoverage(t *testing.T) {
	p := With(Email)
	input := "password=person@example.com"
	base, counts := String(input)
	if len(counts) == 0 {
		t.Fatal("secret fixture not detected")
	}
	if got, n := p.String(input); got != base || n.String() != counts.String() {
		t.Fatal(got, n)
	}
	doc := []byte(`{ "addr@example.org": [1.50,"t\u0040example.org",null,{"password":"prefix:user@example.org:suffix"}] }`)
	want := `{ "addr@example.org": [1.50,"[hidden: email]",null,{"password":"[hidden: password]"}] }`
	got, n, err := p.JSON(doc)
	if err != nil || string(got) != want || n.String() != "email: 1, password: 1" {
		t.Fatal(string(got), n, err)
	}
	if twice, n, err := p.JSON(got); err != nil || len(n) != 0 || string(twice) != want {
		t.Fatal(string(twice), n, err)
	}
	if _, _, err := p.JSON([]byte("{")); err == nil {
		t.Fatal("accepted invalid JSON")
	}
}

func FuzzEmail(f *testing.F) {
	for _, seed := range []string{"alice@example.com", "名@例.公司", "o'neil@blog.test", "a@b@c.d", "git@example.org:o/r", "\xff@\x00", "icon@2x.png", "password=user@example.org"} {
		f.Add(seed)
	}
	p := With(Email)
	f.Fuzz(func(t *testing.T, s string) {
		matches := p.Find(s)
		end := 0
		for _, m := range matches {
			if m.Start < end || m.End <= m.Start || m.End > len(s) {
				t.Fatal("out-of-bounds or overlapping spans")
			}
			end = m.End
		}
		i := 0
		for _, secret := range Find(s) {
			for i < len(matches) && matches[i].End <= secret.Start {
				i++
			}
			if i == len(matches) || matches[i].Start > secret.Start || matches[i].End < secret.End {
				t.Fatal("lost secret coverage")
			}
		}
		doc, _ := json.Marshal(s)
		if out, _, err := p.JSON(doc); err != nil || !json.Valid(out) {
			t.Fatal("invalid JSON")
		}
	})
}

func TestEmailURLContext(t *testing.T) {
	for input, want := range map[string]string{
		"https://user:sample-value@server.example.com/path":             "https://user:[hidden: password]@server.example.com/path",
		"https://example.com/path/user@example.org":                     "https://example.com/path/[hidden: email]",
		"https://example.com/?to=user@example.org&cc=other@example.org": "https://example.com/?to=[hidden: email]&cc=[hidden: email]",
	} {
		if got, _ := With(Email).String(input); got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}
