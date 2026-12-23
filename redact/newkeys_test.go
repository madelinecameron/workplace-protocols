package redact

import (
	"encoding/base64"
	"testing"
)

func newKeys() map[string]string {
	return map[string]string{
		"xai key":     "xa" + "i-" + random(80, mixed),
		"mailbox key": "mb" + "x_" + random(43, mixed+"_-"),
		"credential":  base64.StdEncoding.EncodeToString([]byte("agent:" + random(8, mixed))),
	}
}

func TestHidesNewKeysInContext(t *testing.T) {
	for kind, key := range newKeys() {
		text := key
		if kind == "credential" {
			text = "Authorization: Basic " + key
		}
		for name, wrap := range map[string]string{
			"sentence": "log: used " + text + " for login",
			"shell":    `curl -s -H "` + text + `" https://example.com`,
		} {
			t.Run(kind+" "+name, func(t *testing.T) { checkHidden(t, wrap, kind, key) })
		}
		t.Run(kind+" json", func(t *testing.T) {
			doc, counts, err := JSON([]byte(quoteJSON(t, map[string]string{"note": "x " + text})))
			if err != nil || counts[kind] == 0 || containsStr(string(doc), key) {
				t.Errorf("not hidden: %v %v", counts, err)
			}
		})
	}
}

func containsStr(a, b string) bool {
	for i := 0; i+len(b) <= len(a); i++ {
		if a[i:i+len(b)] == b {
			return true
		}
	}
	return false
}

func TestLeavesNewKeyLookalikesAlone(t *testing.T) {
	for name, text := range map[string]string{
		"mbx prose":      "The mbx_ prefix marks a mailbox key.",
		"xai prose":      "Keys from xai- start with that prefix.",
		"basic variable": "Authorization: Basic $TOKEN",
		"basic angle":    "Authorization: Basic <token>",
		"basic words":    "Basic authorization is on",
	} {
		t.Run(name, func(t *testing.T) {
			if got, counts := String(text); got != text {
				t.Errorf("changed %v:\n%s", counts, got)
			}
		})
	}
}
