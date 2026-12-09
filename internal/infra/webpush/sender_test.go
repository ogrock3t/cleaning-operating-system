package webpush

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSendVAPIDClaims(t *testing.T) {
	for _, subject := range []string{"mailto:admin@example.com", "https://cleanops.example.com"} {
		t.Run(subject, func(t *testing.T) {
			keys, err := GenerateKeys()
			if err != nil {
				t.Fatal(err)
			}
			publicBytes, err := base64.RawURLEncoding.DecodeString(keys.Public)
			if err != nil {
				t.Fatal(err)
			}
			x, y := elliptic.Unmarshal(elliptic.P256(), publicBytes)
			public := &ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}
			_, clientX, clientY, err := elliptic.GenerateKey(elliptic.P256(), rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			sender := New(keys, subject)
			called := false
			sender.client.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
				called = true
				header := r.Header.Get("Authorization")
				tokenText := strings.Split(strings.TrimPrefix(header, "vapid t="), ",")[0]
				token, err := jwt.Parse(tokenText, func(*jwt.Token) (any, error) { return public, nil },
					jwt.WithValidMethods([]string{"ES256"}), jwt.WithAudience("https://web.push.apple.com"))
				if err != nil {
					t.Fatal(err)
				}
				actual, err := token.Claims.GetSubject()
				if err != nil || actual != subject {
					t.Fatalf("subject = %q, want %q; error = %v", actual, subject, err)
				}
				return &http.Response{StatusCode: http.StatusCreated, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
			})
			status, _, err := sender.Send(context.Background(), model.PushDelivery{
				ID: uuid.New(), Endpoint: "https://web.push.apple.com/test", ExpiresAt: time.Now().Add(time.Minute),
				P256DH: base64.RawURLEncoding.EncodeToString(elliptic.Marshal(elliptic.P256(), clientX, clientY)),
				Auth:   base64.RawURLEncoding.EncodeToString(make([]byte, 16)),
			}, []byte(`{"title":"Test"}`))
			if err != nil || status != http.StatusCreated || !called {
				t.Fatalf("status=%d, called=%v, error=%v", status, called, err)
			}
		})
	}
}
