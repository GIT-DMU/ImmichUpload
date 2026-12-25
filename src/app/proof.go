package app

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"math/big"
	"strconv"
	"strings"
	"time"
)

// Every device has a key pair, whose private key the browser does not hand out. The cookie only says
// which device it is. To do anything, the device has to sign a challenge with its key and gets passes
// that are valid for a short time. So a copied cookie is of no use on another device.

// ProofLifetime is how long the passes are valid. Shorter in the tests.
var ProofLifetime = 15 * time.Minute

const challengeLifetime = 2 * time.Minute

// What a pass is good for
const (
	forChallenge = "challenge" // only to be signed
	forAPI       = "api"       // sent as a header by the page
	forMedia     = "media"     // sent as a cookie, because pictures and videos cannot send headers
)

// passes are signed by the server and not stored. After a restart, devices prove themselves again.
type passes struct{ secret []byte }

func (p passes) sign(content string) string {
	mac := hmac.New(sha256.New, p.secret)
	mac.Write([]byte(content))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (p passes) issue(purpose, deviceID string, lifetime time.Duration) string {
	content := purpose + "." + deviceID + "." + strconv.FormatInt(time.Now().Add(lifetime).UnixMilli(), 10)
	return content + "." + p.sign(content)
}

// check returns the ID of the device the pass was issued for, or "" if it is not valid.
func (p passes) check(purpose, pass string) string {
	end := strings.LastIndex(pass, ".")
	if end < 0 || !hmac.Equal([]byte(pass[end+1:]), []byte(p.sign(pass[:end]))) {
		return ""
	}
	parts := strings.Split(pass[:end], ".")
	if len(parts) != 3 || parts[0] != purpose {
		return ""
	}
	if expires, err := strconv.ParseInt(parts[2], 10, 64); err != nil || time.Now().UnixMilli() >= expires {
		return ""
	}
	return parts[1]
}

// parsePublicKey accepts what a browser exports as "spki" for ECDSA with P-256.
func parsePublicKey(data []byte) *ecdsa.PublicKey {
	parsed, err := x509.ParsePKIXPublicKey(data)
	if err != nil {
		return nil
	}
	key, ok := parsed.(*ecdsa.PublicKey)
	if !ok || key.Curve != elliptic.P256() {
		return nil
	}
	return key
}

// signedBy checks a signature in the format of browsers: r and s, 32 bytes each.
func signedBy(publicKey []byte, text string, signature []byte) bool {
	key := parsePublicKey(publicKey)
	if key == nil || len(signature) != 64 {
		return false
	}
	hash := sha256.Sum256([]byte(text))
	r, s := new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])
	return ecdsa.Verify(key, hash[:], r, s)
}
