package redact

import (
	"regexp"
	"strings"
)

var (
	cookieHeader = regexp.MustCompile(`(?i)\b(?:set-cookie|cookie):[ \t]*([^\r\n]+)`)
	urlQuery     = regexp.MustCompile(`(?i)(?:https?://|/)[^\s"'< >?#]*\?[^\s"'<>#]+`)
	accessParam  = regexp.MustCompile(`(?i)[?&](?:access_token|refresh_token|token|signature|sig|x-amz-signature|x-goog-signature|api_key|client_secret)=([^&\s#"']+)`)
	authPath     = regexp.MustCompile(`(?i)/(?:oauth2?|reset(?:-password)?|password/reset|magic(?:-link)?|signin|auth|login|callback)(?:/|\?)`)
	authCode     = regexp.MustCompile(`(?i)[?&](?:code|ticket|key)=([^&\s#"']+)`)
)

// SensitiveCell checks a table value against its column name. Preserve
// configuration placeholders while protecting short passwords and PINs.
func SensitiveCell(name, value string) bool {
	if value == "" || placeholder.MatchString(value) {
		return false
	}
	switch strings.ToLower(name) {
	case "authorization", "proxy-authorization", "cookie", "set-cookie", "session_cookie", "auth_cookie":
		return true
	}
	return isSecretName(name) && !notSecret.MatchString(name) && (password.MatchString(name) || looksRandom(value) || isSecretValue(name, ":", value, true))
}

func transportSecrets(s string) []Match {
	var found []Match
	for _, m := range cookieHeader.FindAllStringSubmatchIndex(s, -1) {
		if !strings.HasPrefix(s[m[2]:m[3]], "[hidden:") {
			found = append(found, Match{"cookie", m[2], m[3]})
		}
	}
	for _, span := range urlQuery.FindAllStringIndex(s, -1) {
		u := s[span[0]:span[1]]
		params := accessParam.FindAllStringSubmatchIndex(u, -1)
		if authPath.MatchString(u[:strings.IndexByte(u, '?')+1]) {
			params = append(params, authCode.FindAllStringSubmatchIndex(u, -1)...)
		}
		for _, m := range params {
			if !strings.HasPrefix(u[m[2]:m[3]], "[hidden:") {
				found = append(found, Match{"credential", span[0] + m[2], span[0] + m[3]})
			}
		}
	}
	return found
}
