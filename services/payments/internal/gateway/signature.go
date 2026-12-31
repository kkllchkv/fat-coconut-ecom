package gateway

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

const signatureTTL = 5 * time.Minute

// ValidSignature проверяет X-Signature: t=<unix-время>,v1=HMAC-SHA256(секрет, "<t>.<тело>").
// Время входит в подпись, поэтому старый перехваченный запрос повторить нельзя.
func ValidSignature(secret []byte, header string, body []byte, now time.Time) bool {
	var stamp, signature string
	for part := range strings.SplitSeq(header, ",") {
		name, value, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch name {
		case "t":
			stamp = value
		case "v1":
			signature = value
		}
	}
	seconds, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil {
		return false
	}
	if age := now.Unix() - seconds; age > int64(signatureTTL.Seconds()) || age < -int64(signatureTTL.Seconds()) {
		return false
	}
	got, err := hex.DecodeString(signature)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(stamp + "."))
	mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}
