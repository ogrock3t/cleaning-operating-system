package location

import (
	"encoding/base64"
	"errors"
)

var ErrQRNotFound = errors.New("QR code not found")

func ValidQR(token string) bool {
	if len(token) != 22 {
		return false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	return err == nil && len(raw) == 16
}
