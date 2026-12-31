package gateway

import (
	"testing"
	"time"
)

func TestValidSignature(t *testing.T) {
	// Подпись посчитана отдельно: printf '1000.{}' | openssl dgst -sha256 -hmac secret
	const header = "t=1000,v1=026360fb6284f077f1148b1ae7c62679730497810a6a0321574de01e8b009e7a"
	cases := []struct {
		name, secret, header, body string
		now                        int64
		want                       bool
	}{
		{"верная", "secret", header, "{}", 1000, true},
		{"через 5 минут", "secret", header, "{}", 1300, true},
		{"устарела", "secret", header, "{}", 1301, false},
		{"из будущего", "secret", header, "{}", 699, false},
		{"другое тело", "secret", header, "{ }", 1000, false},
		{"другой секрет", "other", header, "{}", 1000, false},
		{"подменили время", "secret", "t=1001" + header[6:], "{}", 1000, false},
		{"пусто", "secret", "", "{}", 1000, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ValidSignature([]byte(c.secret), c.header, []byte(c.body), time.Unix(c.now, 0)); got != c.want {
				t.Fatalf("получили %v", got)
			}
		})
	}
}
