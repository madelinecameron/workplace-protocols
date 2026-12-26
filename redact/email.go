package redact

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Scan out from each @ so malformed addresses cannot yield a plausible suffix.
// Bound quoted names and URL context separately from ordinary address text.
func appendEmails(found []Match, s string) []Match {
	for at, c := range s {
		if c != '@' {
			continue
		}
		start, end := localStart(s, at), domainEnd(s, at+1)
		if start == at || end == at+1 || start > 0 && s[start-1] == '@' || end < len(s) && s[end] == '@' {
			continue
		}
		local, host := s[start:at], s[at+1:end]
		if strings.HasPrefix(local, "'") && end < len(s) && s[end] == '\'' {
			start++
			local = local[1:]
		}
		if local == "" || !mailHost(host) {
			continue
		}
		if local[0] != '"' && (local[0] == '.' || strings.HasSuffix(local, ".") || strings.Contains(local, "..")) {
			continue
		}
		if assetScale.MatchString(host) || local == "git" && remotePath.MatchString(s[end:]) {
			continue
		}
		// In a URL the @ separates user information from the destination host.
		if urlUser.MatchString(s[max(0, at-512):at]) {
			continue
		}
		found = append(found, Match{Kind: "email", Start: start, End: end})
	}
	return found
}

var (
	urlUser     = regexp.MustCompile(`://[^\s:/@"'<>?#]*(?::[^\s/@"'<>]*)?$`)
	quotedLocal = regexp.MustCompile(`"(?:[^"\\\r\n]|\\.)+"$`)
	assetScale  = regexp.MustCompile(`(?i)^[1-9][0-9]*x\.(png|jpe?g|webp|gif|svg|avif|ico)$`)
	remotePath  = regexp.MustCompile(`^:[^/\s]+/[^\s]+`)
)

func localStart(s string, at int) int {
	if at > 0 && s[at-1] == '"' {
		offset := max(0, at-256)
		if pos := quotedLocal.FindStringIndex(s[offset:at]); pos != nil {
			return offset + pos[0]
		}
		return at
	}
	i := at
	for i > 0 {
		r, n := utf8.DecodeLastRuneInString(s[:i])
		if !mailChar(r) && !strings.ContainsRune(".’‐‑!/#$%&'*+^_\x60{|}~-", r) {
			break
		}
		i -= n
	}
	// Keep a path or URL prefix when the address is a path component.
	if strings.HasPrefix(s[i:at], "/") {
		return i + strings.LastIndexByte(s[i:at], '/') + 1
	}
	return i
}

func mailChar(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) }

func domainEnd(s string, start int) int {
	end := start
	for _, r := range s[start:] {
		if !mailChar(r) && r != '-' && r != '.' && r != '_' {
			break
		}
		end += utf8.RuneLen(r)
	}
	return start + len(strings.TrimRight(s[start:end], "."))
}

func mailHost(host string) bool {
	if len(host) > 253 || !strings.Contains(host, ".") || strings.Contains(host, "_") {
		return false
	}
	for part := range strings.SplitSeq(host, ".") {
		if len(part) == 0 || len(part) > 63 || part[0] == '-' || part[len(part)-1] == '-' {
			return false
		}
	}
	tld := host[strings.LastIndexByte(host, '.')+1:]
	if strings.HasPrefix(strings.ToLower(tld), "xn--") {
		return len(tld) > 4
	}
	if utf8.RuneCountInString(tld) < 2 {
		return false
	}
	for _, r := range tld {
		if !unicode.IsLetter(r) && !unicode.IsMark(r) {
			return false
		}
	}
	return true
}
