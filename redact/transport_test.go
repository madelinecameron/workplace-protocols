package redact

import (
	"strings"
	"testing"
)

func TestTransportSecrets(t *testing.T) {
	for _, text := range []string{"https://example.invalid/reset?code=sample-value&trace=12", "/oauth/callback?state=z&code=sample-value", "https://example.invalid/blob?X-Amz-Signature=sample-value", "Cookie: session=sample-value; id=4\nstatus=401", "Set-Cookie: id=sample-value; Secure"} {
		got, _ := String(text)
		again, _ := String(got)
		if strings.Contains(got, "sample-value") || got != again {
			t.Errorf("unexpected masking %q -> %q", got, again)
		}
	}
	for _, text := range []string{"/jobs?code=23505&attempt=2", "job=retry status=401", "@contextlib.contextmanager", "request_id=1234", "worker=10.0.1.3"} {
		if got, _ := String(text); got != text {
			t.Error("changed diagnostic", text)
		}
	}
	for _, name := range []string{"password", "db_password", "api_key", "cookie", "access_token"} {
		if !DatabaseCell(name, "dA123BA8mK9aoZ491") {
			t.Error(name)
		}
	}
	for _, name := range []string{"job_id", "session_id", "primary_key", "attempt", "status"} {
		if DatabaseCell(name, "dA123BA8mK9aoZ491") {
			t.Error(name)
		}
	}
	for _, value := range []string{"missing", "changeme", "unset"} {
		if SensitiveCell("password", value) || DatabaseCell("password", value) {
			t.Error(value)
		}
	}
	out, _, err := JSON([]byte(`{"cookie":"sample-value","trace":44}`))
	if err != nil || string(out) != `{"cookie":"[hidden: cookie]","trace":44}` {
		t.Fatal(string(out), err)
	}
}

func TestCellSource(t *testing.T) {
	for _, v := range []string{"short", "123456"} {
		if SensitiveCell("password", v) || !DatabaseCell("password", v) {
			t.Error(v)
		}
		if got, _ := String("password  " + v); got != "password  "+v {
			t.Error(got)
		}
	}
}
