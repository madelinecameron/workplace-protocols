package redact

import (
	"encoding/base64"
	"math"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var rules = []func(string) []Match{
	transportSecrets, privateKeys, encodedKeys, keyLines, tokens, urlPasswords, authHeaders, assignments, tables, commandFlags,
}

// A name that holds a secret, such as API_KEY, db-password or clientSecret.
const name = `(?:[A-Za-z0-9]+[_.-])*(?:[A-Za-z0-9]*(?:password|passwd|passphrase|secret|token|credentials?|api_?key|private_?key|access_?key|signing_?key)|(?:[A-Za-z0-9]+[_-])+key|[A-Za-z0-9]{2,}Key|pwd|dsn)(?:_(?:v?\d+|prod|dev|test|live|reserve|old|new|value))?`

var (
	nameOnly = regexp.MustCompile(`(?i)^(?:` + name + `)$`)
	assigned = regexp.MustCompile(`(?i)^(?:"(` + name + `)"|'(` + name + `)'|(` + name + `))` +
		`([ \t]*(?:=>|[:=])[ \t]*|[ \t]+\|[ \t]+)` +
		`(?:"((?:[^"\\\n]|\\.)*)"|'([^'\n]*)'|([^\s"',;)}\]]+))`)
	table       = regexp.MustCompile(`(?i)^[ \t]*(?:` + name + `)(?:[ \t]{2,}|\t)(\S+)[ \t]*$`)
	commandFlag = regexp.MustCompile(`(?i)^--(?:` + name + `)[= ]([^\s"'$<-][^\s"']{7,})`)

	urlPassword = regexp.MustCompile(`^://[^\s:/@"'<>]*:([^\s/@"'<>]{3,})@`)
	authHeader  = regexp.MustCompile(`(?i)\b(?:authorization["']?\s*[:=]\s*["']?(?:bearer|token)\s+|bearer\s+)([A-Za-z0-9._~+/=-]{12,})`)

	basicHeader = regexp.MustCompile(`(?i)\bauthorization["']?\s*[:=]\s*["']?basic\s+([A-Za-z0-9+/_-]+={0,2})`)

	beginKey   = regexp.MustCompile(`-----BEGIN ([A-Z0-9 ]*)PRIVATE KEY( BLOCK)?-----`)
	publicPEM  = regexp.MustCompile(`(?s)-----BEGIN (?:TRUSTED |X509 )?(?:CERTIFICATE|CERTIFICATE REQUEST|(?:RSA )?PUBLIC KEY|PGP PUBLIC KEY BLOCK)-----.*?-----END [A-Z0-9 ]+-----`)
	keyToken   = regexp.MustCompile(`^(?:\s|\\[nrt])*([A-Za-z0-9+/]+={0,2})`)
	keyHeader  = regexp.MustCompile(`^(?:\s|\\[nrt])*(?:Proc-Type|DEK-Info|Version|Comment): [^\n\\]*`)
	encodedKey = regexp.MustCompile(`\bLS0tLS1CRUdJTi[A-Za-z0-9+/]*={0,2}(?:\s+[A-Za-z0-9+/]{16,}={0,2})*`)

	placeholder = regexp.MustCompile(`(?i)^(?:\$|<|\{|%|\*+$|x{3,}$|\.{3}|vault:|op:|env:|file:|https?:|[~.]?/|\[hidden|\[?redacted|(?:true|false|null|none|nil|undefined|unset|set|yes|no|ok|missing|required|optional|string|number|int|bool(?:ean)?|str|bytes|object|any|unknown|secret|token|password|example|changeme|placeholder)\b)`)
	notSecret   = regexp.MustCompile(`(?i)(?:public|machine|node|lock|primary|foreign|sort|cache|partition|idempotency|dedupe|group|object)[_-]?key$|card_?token$|^(?:next|page|sync|continuation|cursor)[_-]?.*token$`)
	filePath    = regexp.MustCompile(`(?i)^[\w.-]+(?:/[\w.-]+)+\.[a-z][a-z0-9]{1,4}$`)
	numeric     = regexp.MustCompile(`^[\d.,:]+$`)
	envName     = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
	password    = regexp.MustCompile(`(?i)pass(?:word|wd|phrase)|pwd`)
	phraseName  = regexp.MustCompile(`(?i)(?:password|passphrase|secret|api[_-]?key)$`)
	phrase      = regexp.MustCompile(`(?i)^[a-z]{3,}(?:[-_][a-z]{3,}){2,}$`)
	secretWord  = regexp.MustCompile(`(?i)key|secret|token|password|credential`)
)

// vendor is a token format that names its issuer. The expression only runs on
// text that holds one of the needles.
type vendor struct {
	kind    string
	needles []string
	expr    *regexp.Regexp
}

var vendors = []vendor{
	{"github token", []string{"ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_"}, regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,255}|ghs_[A-Za-z0-9._-]{36,}|github_pat_[A-Za-z0-9_]{60,255})`)},
	{"gitlab token", []string{"glpat-", "gldt-", "glrt-", "glptt-", "glcbt-"}, regexp.MustCompile(`\bgl(?:pat|dt|rt|ptt|cbt)-[A-Za-z0-9_-]{20,}`)},
	{"stripe key", []string{"k_live_", "k_test_", "whsec_", "rkcs_"}, regexp.MustCompile(`\b(?:[srp]k_(?:live|test)|whsec|rkcs)_[A-Za-z0-9]{16,}`)},
	{"api key", []string{"sk-"}, regexp.MustCompile(`\bsk-(?:[a-z]+[0-9]*-)*[A-Za-z0-9_-]{20,}`)},
	{"slack token", []string{"xox"}, regexp.MustCompile(`\bxox[abeprs]-[A-Za-z0-9-]{10,}`)},
	{"slack webhook", []string{"hooks.slack.com"}, regexp.MustCompile(`https://hooks\.slack\.com/services/[A-Za-z0-9/]{20,}`)},
	{"discord webhook", []string{"/api/webhooks/"}, regexp.MustCompile(`https://(?:\w+\.)?discord(?:app)?\.com/api/webhooks/\d+/[\w-]{20,}`)},
	{"aws key", []string{"AKIA", "ASIA"}, regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`)},
	{"google key", []string{"AIza"}, regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}`)},
	{"google token", []string{"ya29."}, regexp.MustCompile(`\bya29\.[0-9A-Za-z_-]{20,}`)},
	{"vault token", []string{"hvs.", "hvb.", "hvr."}, regexp.MustCompile(`\bhv[sbr]\.[A-Za-z0-9_-]{20,}`)},
	{"tailscale key", []string{"tskey-"}, regexp.MustCompile(`\btskey-[a-z]+-[A-Za-z0-9]+-[A-Za-z0-9]{16,}`)},
	{"linear key", []string{"lin_"}, regexp.MustCompile(`\blin_(?:api|oauth)_[A-Za-z0-9]{32,}`)},
	{"xai key", []string{"xai-"}, regexp.MustCompile(`\bxai-[A-Za-z0-9]{40,}`)},
	{"mailbox key", []string{"mbx_"}, regexp.MustCompile(`\bmbx_[A-Za-z0-9_-]{32,}`)},
	{"npm token", []string{"npm_"}, regexp.MustCompile(`\bnpm_[A-Za-z0-9]{36}\b`)},
	{"age key", []string{"AGE-SECRET-KEY-1"}, regexp.MustCompile(`\bAGE-SECRET-KEY-1[0-9A-Z]{50,}`)},
	{"jwt", []string{"eyJ"}, regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`)},
}

var discordToken = regexp.MustCompile(`\b[MNO][A-Za-z0-9]{23,27}\.[\w-]{6}\.[\w-]{27,}`)

func tokens(s string) []Match {
	var out []Match
	for _, v := range vendors {
		for _, needle := range v.needles {
			if strings.Contains(s, needle) {
				out = append(out, whole(v.kind, v.expr, s)...)
				break
			}
		}
	}
	for i := 0; i+7 < len(s); i++ {
		if s[i] == '.' && s[i+7] == '.' {
			return append(out, whole("discord token", discordToken, s)...)
		}
	}
	return out
}

func whole(kind string, expr *regexp.Regexp, s string) []Match {
	var out []Match
	for _, at := range expr.FindAllStringIndex(s, -1) {
		out = append(out, Match{kind, at[0], at[1]})
	}
	return out
}

// privateKeys hides a PEM block. A key that was cut off has no END line, so
// only the key text that follows BEGIN is hidden, and prose that mentions a
// BEGIN line is left alone.
func privateKeys(s string) []Match {
	var out []Match
	for at := 0; ; {
		m := beginKey.FindStringSubmatchIndex(s[at:])
		if m == nil {
			return out
		}
		start, body := at+m[0], at+m[1]
		end := body + keyTextLen(s[body:])
		footer := "-----END " + s[at+m[2]:at+m[3]] + "PRIVATE KEY"
		if i := strings.Index(s[body:], footer); i >= 0 {
			after := body + i + len(footer)
			after += len(s[after:]) - len(strings.TrimPrefix(strings.TrimPrefix(s[after:], " BLOCK"), "-----"))
			end = max(end, after)
		}
		if end > body {
			out = append(out, Match{"private key", start, end})
		}
		at = end
	}
}

func keyTextLen(s string) int {
	n, previous := 0, 0
	for {
		if m := keyHeader.FindStringIndex(s[n:]); m != nil {
			n += m[1]
			continue
		}
		m := keyToken.FindStringSubmatchIndex(s[n:])
		if m == nil {
			return n
		}
		size := m[3] - m[2]
		if size < 16 && previous < 60 {
			return n
		}
		n, previous = n+m[1], size
	}
}

// encodedKeys hides a private key that was base64-encoded again, as Kubernetes
// secrets are. A certificate encoded the same way is public and stays.
func encodedKeys(s string) []Match {
	if !strings.Contains(s, "LS0tLS1CRUdJTi") {
		return nil
	}
	var out []Match
	for _, at := range encodedKey.FindAllStringIndex(s, -1) {
		text := strings.Join(strings.Fields(s[at[0]:at[1]]), "")
		head := text[:min(len(text), 64)]
		plain, _ := base64.StdEncoding.DecodeString(head[:len(head)/4*4])
		if len(plain) < 40 || strings.Contains(string(plain), "PRIVATE KEY") {
			out = append(out, Match{"private key", at[0], at[1]})
		}
	}
	return out
}

// keyLines hides the lines of a private key that lost its BEGIN line or its
// order, for example after sort. Three lines of 64 mixed characters give it
// away; shorter lines beside them are then its last line.
func keyLines(s string) []Match {
	public := publicPEM.FindAllStringIndex(s, -1)
	full := 0
	var out []Match
	for i := 0; i < len(s); {
		if isSpace(s[i]) {
			i++
			continue
		}
		start := i
		for i < len(s) && !isSpace(s[i]) {
			i++
		}
		size := i - start
		if size < 16 || size > 66 || !isKeyLine(s[start:i]) {
			continue
		}
		if len(public) > 0 && within(public, start) {
			continue
		}
		if size == 64 && s[i-1] != '=' {
			full++
		}
		out = append(out, Match{"private key line", start, i})
	}
	if full < 3 {
		return nil
	}
	return out
}

func isKeyLine(s string) bool {
	body := strings.TrimRight(s, "=")
	if len(s)-len(body) > 2 || len(body) > 64 {
		return false
	}
	var lower, upper, digit bool
	for i := range len(body) {
		switch c := body[i]; {
		case c >= 'a' && c <= 'z':
			lower = true
		case c >= 'A' && c <= 'Z':
			upper = true
		case c >= '0' && c <= '9':
			digit = true
		case c != '+' && c != '/':
			return false
		}
	}
	return lower && upper && digit
}

func within(spans [][]int, at int) bool {
	for _, span := range spans {
		if at >= span[0] && at < span[1] {
			return true
		}
	}
	return false
}

func urlPasswords(s string) []Match {
	var out []Match
	for at := 0; ; at += 3 {
		i := strings.Index(s[at:], "://")
		if i < 0 {
			return out
		}
		at += i
		if at == 0 || !isNameByte(s[at-1]) {
			continue
		}
		m := urlPassword.FindStringSubmatchIndex(s[at:])
		if m != nil && !placeholder.MatchString(s[at+m[2]:at+m[3]]) {
			out = append(out, Match{"password", at + m[2], at + m[3]})
		}
	}
}

func authHeaders(s string) []Match {
	if !containsFold(s, "bearer") && !containsFold(s, "authorization") {
		return nil
	}
	var out []Match
	for _, m := range authHeader.FindAllStringSubmatchIndex(s, -1) {
		if looksRandom(s[m[2]:m[3]]) {
			out = append(out, Match{"credential", m[2], m[3]})
		}
	}
	for _, m := range basicHeader.FindAllStringSubmatchIndex(s, -1) {
		if isUserPass(s[m[2]:m[3]]) {
			out = append(out, Match{"credential", m[2], m[3]})
		}
	}
	return out
}

// isUserPass tells a Basic value, which is base64 of "user:password", from a
// word that follows Basic.
func isUserPass(v string) bool {
	v = strings.TrimRight(v, "=")
	for _, enc := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
		if plain, err := enc.DecodeString(v); err == nil && strings.Contains(string(plain), ":") {
			return true
		}
	}
	return false
}

func assignments(s string) []Match {
	var out []Match
	for i := 0; i < len(s); {
		if !isNameByte(s[i]) {
			i++
			continue
		}
		start := i
		for i < len(s) && isNameByte(s[i]) {
			i++
		}
		if !hintsAtSecret(s[start:i]) {
			continue
		}
		m := assignmentAt(s, start)
		if m == nil {
			continue
		}
		label := span(m, 1, 2, 3)
		op := s[m[8]:m[9]]
		value := span(m, 5, 6, 7)
		if isSecretValue(s[label[0]:label[1]], strings.TrimSpace(op), s[value[0]:value[1]], m[14] < 0) {
			out = append(out, Match{strings.ToLower(s[label[0]:label[1]]), value[0], value[1]})
		}
		i = max(i, m[1])
	}
	return out
}

// assignmentAt matches an assignment whose name starts at start, or at the
// quote before it. The positions returned are those in s.
func assignmentAt(s string, start int) []int {
	from := []int{start}
	if start > 0 && (s[start-1] == '"' || s[start-1] == '\'') && (start == 1 || !isNameByte(s[start-2])) {
		from = []int{start - 1, start}
	}
	for _, at := range from {
		if m := assigned.FindStringSubmatchIndex(s[at:]); m != nil {
			for i := range m {
				if m[i] >= 0 {
					m[i] += at
				}
			}
			return m
		}
	}
	return nil
}

func span(m []int, groups ...int) [2]int {
	for _, g := range groups {
		if m[2*g] >= 0 {
			return [2]int{m[2*g], m[2*g+1]}
		}
	}
	return [2]int{}
}

// tables hides the value in "name    value" lines, as printed by tools that
// list settings in columns.
func tables(s string) []Match {
	var out []Match
	for start := 0; start < len(s); {
		end := start
		for end < len(s) && s[end] != '\n' && s[end] != '\r' {
			end++
		}
		line := s[start:end]
		if (strings.Contains(line, "  ") || strings.Contains(line, "\t")) && hintsAtSecret(line) {
			if m := table.FindStringSubmatchIndex(line); m != nil {
				if v := line[m[2]:m[3]]; looksRandom(v) && !placeholder.MatchString(v) {
					out = append(out, Match{"credential", start + m[2], start + m[3]})
				}
			}
		}
		start = end + 1
	}
	return out
}

func commandFlags(s string) []Match {
	var out []Match
	for at := 0; ; at++ {
		i := strings.Index(s[at:], "--")
		if i < 0 {
			return out
		}
		at += i
		if m := commandFlag.FindStringSubmatchIndex(s[at:]); m != nil && looksRandom(s[at+m[2]:at+m[3]]) {
			out = append(out, Match{"credential", at + m[2], at + m[3]})
		}
	}
}

func isSecretName(s string) bool { return hintsAtSecret(s) && nameOnly.MatchString(s) }

// isSecretValue tells a secret from code, a path or a placeholder that was
// given to a secret-sounding name.
func isSecretValue(name, op, value string, quoted bool) bool {
	if notSecret.MatchString(name) || utf8.RuneCountInString(value) < 6 || placeholder.MatchString(value) ||
		filePath.MatchString(value) || numeric.MatchString(value) {
		return false
	}
	if looksRandom(value) {
		return true
	}
	if op != "|" && phraseName.MatchString(name) && phrase.MatchString(value) && !secretWord.MatchString(value) {
		return true
	}
	isPassword := password.MatchString(name)
	if quoted {
		return isPassword && !strings.ContainsFunc(value, unicode.IsSpace)
	}
	if strings.ContainsAny(value, "(){}[]<>") {
		return false
	}
	return envName.MatchString(name) && op == "=" ||
		isPassword && strings.ContainsFunc(value, func(r rune) bool { return !isLetter(r) })
}

func isLetter(r rune) bool { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_' }

func looksRandom(s string) bool {
	if utf8.RuneCountInString(s) < 12 || !strings.ContainsAny(s, "0123456789") ||
		!strings.ContainsFunc(s, func(r rune) bool { return r != '_' && isLetter(r) }) ||
		strings.ContainsFunc(s, func(r rune) bool { return r == '(' || r == ')' || unicode.IsSpace(r) }) {
		return false
	}
	return entropy(s) >= 3
}

func entropy(s string) float64 {
	seen := map[rune]int{}
	total := 0
	for _, r := range s {
		seen[r]++
		total++
	}
	bits := 0.0
	for _, n := range seen {
		p := float64(n) / float64(total)
		bits -= p * math.Log2(p)
	}
	return bits
}

// hintsAtSecret is a cheap test that every name matching the expression passes.
func hintsAtSecret(s string) bool {
	for i := 0; i+3 <= len(s); i++ {
		switch s[i] | 0x20 {
		case 'k':
			if strings.EqualFold(s[i:i+3], "key") {
				return true
			}
		case 'p':
			if strings.EqualFold(s[i:i+3], "pwd") || i+4 <= len(s) && strings.EqualFold(s[i:i+4], "pass") {
				return true
			}
		case 'd':
			if strings.EqualFold(s[i:i+3], "dsn") {
				return true
			}
		case 's':
			if i+6 <= len(s) && strings.EqualFold(s[i:i+6], "secret") {
				return true
			}
		case 't':
			if i+5 <= len(s) && strings.EqualFold(s[i:i+5], "token") {
				return true
			}
		case 'c':
			if i+10 <= len(s) && strings.EqualFold(s[i:i+10], "credential") {
				return true
			}
		}
	}
	return false
}

func containsFold(s, lower string) bool {
	for i := 0; i+len(lower) <= len(s); i++ {
		if s[i]|0x20 == lower[0] && strings.EqualFold(s[i:i+len(lower)], lower) {
			return true
		}
	}
	return false
}

func isNameByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
		c == '_' || c == '$' || c == '.' || c == '-'
}

func isSpace(c byte) bool { return c == ' ' || c >= '\t' && c <= '\r' }
