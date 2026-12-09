package webpush

import (
	"context"
	webpush "github.com/SherClockHolmes/webpush-go"
	rules "github.com/ogrock3t/cleaning-operating-system/internal/domain/push"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Sender struct {
	keys    model.PushKeys
	subject string
	client  *http.Client
}

func GenerateKeys() (model.PushKeys, error) {
	private, public, e := webpush.GenerateVAPIDKeys()
	return model.PushKeys{Public: public, Private: private}, e
}
func New(keys model.PushKeys, subject string) *Sender {
	// webpush-go adds mailto: to non-HTTPS subscribers itself.
	return &Sender{keys: keys, subject: strings.TrimPrefix(subject, "mailto:"), client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (s *Sender) Send(ctx context.Context, d model.PushDelivery, payload []byte) (int, time.Duration, error) {
	if !rules.ValidEndpoint(d.Endpoint) {
		return 400, 0, rules.ErrInvalid
	}
	ttl := max(1, min(600, int(time.Until(d.ExpiresAt).Seconds())))
	response, e := webpush.SendNotificationWithContext(ctx, payload, &webpush.Subscription{Endpoint: d.Endpoint, Keys: webpush.Keys{P256dh: d.P256DH, Auth: d.Auth}}, &webpush.Options{
		HTTPClient: s.client, Subscriber: s.subject, VAPIDPublicKey: s.keys.Public, VAPIDPrivateKey: s.keys.Private, TTL: ttl, Topic: d.ID.String()[:32], Urgency: webpush.UrgencyHigh,
	})
	if e != nil {
		return 0, 0, e
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
	var retry time.Duration
	raw := response.Header.Get("Retry-After")
	if seconds, e := strconv.Atoi(raw); e == nil {
		retry = time.Duration(max(0, min(seconds, 3600))) * time.Second
	} else if at, e := http.ParseTime(raw); e == nil {
		retry = max(0, min(time.Until(at), time.Hour))
	}
	return response.StatusCode, retry, nil
}
