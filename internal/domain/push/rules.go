package push

import (
	"crypto/ecdh"
	"encoding/base64"
	"errors"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	"net/url"
	"strings"
)

var (
	ErrInvalid      = errors.New("invalid push subscription")
	ErrNotFound     = errors.New("push subscription not found")
	ErrRateLimit    = errors.New("push test rate limit")
	ErrDevicesLimit = errors.New("push devices limit")
)

func ValidEndpoint(s string) bool {
	u, e := url.Parse(s)
	if e != nil || len(s) > 2048 || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || u.Fragment != "" || u.Opaque != "" || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	// Standard browser push providers only. An account cannot turn the sender into an arbitrary HTTP client.
	host := strings.ToLower(u.Hostname())
	return host == "fcm.googleapis.com" || host == "updates.push.services.mozilla.com" || strings.HasSuffix(host, ".push.services.mozilla.com") || host == "web.push.apple.com" || strings.HasSuffix(host, ".push.apple.com") || strings.HasSuffix(host, ".notify.windows.com")
}
func Validate(s model.PushSubscription) error {
	if !ValidEndpoint(s.Endpoint) {
		return ErrInvalid
	}
	key, e := base64.RawURLEncoding.DecodeString(s.Keys.P256DH)
	if e != nil || len(key) != 65 {
		return ErrInvalid
	}
	if _, e = ecdh.P256().NewPublicKey(key); e != nil {
		return ErrInvalid
	}
	auth, e := base64.RawURLEncoding.DecodeString(s.Keys.Auth)
	if e != nil || len(auth) != 16 {
		return ErrInvalid
	}
	return nil
}
