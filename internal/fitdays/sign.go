package fitdays

import (
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// LegacyPasswordDigest mirrors the legacy app: MD5_upper(MD5_upper(pw+"hx")).
func LegacyPasswordDigest(password string) string {
	return MD5Upper(MD5Upper(password + "hx"))
}

// V2PasswordHash is the FitDays 2.0 login digest (double uppercase md5 of the plain password).
func V2PasswordHash(password string) string { return MD5Upper(MD5Upper(password)) }

// PlusPasswordDigests returns the FitDays+ access_code and access_sign.
func PlusPasswordDigests(password string) (accessCode, accessSign string) {
	accessCode = MD5Lower(MD5Lower(password + "fitdayspro"))
	accessSign = MD5Lower(MD5Lower(JavaURLEncode(password + "fitdayspro")))
	return accessCode, accessSign
}

// MD5Lower returns a lowercase hex MD5 digest.
func MD5Lower(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

// MD5Upper returns an uppercase hex MD5 digest.
func MD5Upper(s string) string {
	return strings.ToUpper(MD5Lower(s))
}

// JavaURLEncode matches Java URLEncoder.encode(s, "UTF-8"): space becomes
// "+", "*" stays literal and "~" becomes "%7E".
func JavaURLEncode(s string) string {
	// Go escapes "*" and leaves "~"; Java does the opposite.
	s = strings.ReplaceAll(url.QueryEscape(s), "%2A", "*")
	return strings.ReplaceAll(s, "~", "%7E")
}

// SignLegacy signs the alphabetical k=v&... query string plus "hxsign".
func SignLegacy(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(params[k])
	}
	b.WriteString("hxsign")
	return MD5Lower(JavaURLEncode(b.String()))
}

// SignPlus signs the alphabetical k=v&... header string plus "fitdayspro".
func SignPlus(headers map[string]string) string {
	keys := make([]string, 0, len(headers))
	for k := range headers {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(headers[k])
	}
	b.WriteString("fitdayspro")
	return MD5Lower(JavaURLEncode(b.String()))
}

// NewClientID returns the legacy client id: uppercase MD5 of a UUIDv4.
func NewClientID() string { return MD5Upper(newUUIDv4()) }

// NewRequestID returns a lowercase MD5 of a UUIDv4.
func NewRequestID() string { return MD5Lower(newUUIDv4()) }

func newUUIDv4() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("fitdays: crypto/rand failed: " + err.Error())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
