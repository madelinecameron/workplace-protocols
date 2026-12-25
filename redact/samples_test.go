package redact

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"slices"
	"strings"
	"testing"
)

const (
	upper  = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	lower  = "abcdefghijklmnopqrstuvwxyz"
	digits = "0123456789"
	mixed  = upper + lower + digits
)

// random returns n characters with at least one lower, one upper and one digit
// when the alphabet has them.
func random(n int, alphabet string) string {
	for {
		b := make([]byte, n)
		for i := range b {
			at, _ := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
			b[i] = alphabet[at.Int64()]
		}
		s := string(b)
		complete := entropy(s) >= 3 || n < 12
		for _, set := range []string{lower, upper, digits} {
			if strings.Contains(alphabet, set) && !strings.ContainsAny(s, set) {
				complete = false
			}
		}
		if complete {
			return s
		}
	}
}

func hexOf(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func words() string { return "maple-river-copper-staple" }

func vendorTokens() map[string]string {
	return map[string]string{
		"github token":    "gh" + "p_" + random(36, mixed),
		"gitlab token":    "gl" + "pat-" + random(20, mixed),
		"stripe key":      "sk_" + "live_" + random(40, mixed),
		"api key":         "sk-" + "ant-api03-" + random(80, mixed),
		"slack token":     "xox" + "b-" + random(12, digits) + "-" + random(24, mixed),
		"slack webhook":   "https://hooks." + "slack.com/services/T" + random(8, upper) + "/B" + random(8, upper) + "/" + random(24, mixed),
		"discord webhook": "https://discord." + "com/api/webhooks/" + random(18, digits) + "/" + random(68, mixed),
		"discord token":   "M" + random(23, mixed) + "." + random(6, mixed) + "." + random(38, mixed),
		"aws key":         "AK" + "IA" + random(16, upper+digits),
		"google key":      "AI" + "za" + random(35, mixed),
		"google token":    "ya" + "29." + random(60, mixed),
		"vault token":     "hv" + "s." + random(90, mixed),
		"tailscale key":   "ts" + "key-auth-" + random(12, mixed) + "-" + random(32, mixed),
		"linear key":      "lin_" + "api_" + random(40, mixed),
		"npm token":       "np" + "m_" + random(36, mixed),
		"age key":         "AGE-" + "SECRET-KEY-1" + random(58, upper+digits),
		"jwt":             "ey" + "J" + random(20, mixed) + ".ey" + "J" + random(60, mixed) + "." + random(43, mixed),
	}
}

func privateKey(t testing.TB) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
}

func fullLines(key string) []string {
	return slices.DeleteFunc(strings.Split(key, "\n"), func(l string) bool { return len(l) != 64 })
}

func certificate() string {
	body := base64.StdEncoding.EncodeToString([]byte(random(900, mixed)))
	var lines []string
	for chunk := range slices.Chunk([]byte(body), 64) {
		lines = append(lines, string(chunk))
	}
	return "-----BEGIN CERTIFICATE-----\n" + strings.Join(lines, "\n") + "\n-----END CERTIFICATE-----\n"
}

func quoteJSON(t testing.TB, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
