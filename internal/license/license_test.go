package license

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"tadpole.work/tadpole/internal/store"
)

const webhookSecret = "whsec_test"

type outbox struct {
	mu   sync.Mutex
	sent []string
}

func (o *outbox) Send(_ context.Context, to, subject, text string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.sent = append(o.sent, to+"|"+subject+"|"+text)
	return nil
}

func (o *outbox) wait(t *testing.T, n int) []string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		o.mu.Lock()
		if len(o.sent) >= n {
			out := append([]string(nil), o.sent...)
			o.mu.Unlock()
			return out
		}
		o.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("expected %d emails", n)
	return nil
}

func sign(payload []byte, at time.Time) string {
	ts := fmt.Sprint(at.Unix())
	mac := hmac.New(sha256.New, []byte(webhookSecret))
	mac.Write([]byte(ts + "."))
	mac.Write(payload)
	return "t=" + ts + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

func TestVerifySignature(t *testing.T) {
	payload := []byte(`{"id":"evt_1"}`)
	now := time.Now()
	if err := VerifySignature(payload, sign(payload, now), webhookSecret, now); err != nil {
		t.Fatal(err)
	}
	if err := VerifySignature([]byte(`{"id":"evt_2"}`), sign(payload, now), webhookSecret, now); err == nil {
		t.Fatal("a changed body must fail")
	}
	if err := VerifySignature(payload, sign(payload, now), "whsec_other", now); err == nil {
		t.Fatal("a different secret must fail")
	}
	if err := VerifySignature(payload, sign(payload, now.Add(-time.Hour)), webhookSecret, now); err == nil {
		t.Fatal("an old timestamp must fail")
	}
}

type env struct {
	server *Server
	store  *store.Store
	mail   *outbox
	http   http.Handler
}

func newEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "server.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	sealer, err := NewSealer("server-secret")
	if err != nil {
		t.Fatal(err)
	}
	box := &outbox{}
	s := &Server{Store: st, Auth: &Authenticator{Store: st, Secret: "server-secret"}, Sealer: sealer, WebhookKey: webhookSecret,
		Mailer: box, SiteURL: "https://tadpole.work", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	mux := http.NewServeMux()
	s.Register(mux)
	return &env{server: s, store: st, mail: box, http: mux}
}

func (e *env) do(t *testing.T, method, path, auth string, body any, headers map[string]string) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if raw, ok := body.([]byte); ok {
		reader = strings.NewReader(string(raw))
	} else if body != nil {
		b, _ := json.Marshal(body)
		reader = strings.NewReader(string(b))
	}
	req := httptest.NewRequest(method, path, reader)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.http.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (e *env) event(t *testing.T, id, typ string, object map[string]any) int {
	t.Helper()
	payload, _ := json.Marshal(map[string]any{"id": id, "type": typ, "data": map[string]any{"object": object}})
	code, _ := e.do(t, "POST", "/v1/stripe/webhook", "", payload, map[string]string{"Stripe-Signature": sign(payload, time.Now())})
	return code
}

func paid(session string) map[string]any {
	return map[string]any{"id": session, "payment_status": "paid", "amount_total": 4900, "currency": "gbp",
		"payment_intent": "pi_" + session, "customer_details": map[string]any{"email": "Buyer@Example.com"},
		"metadata": map[string]any{"product": "tadpole"}}
}

func TestIgnoresCheckoutsForOtherProducts(t *testing.T) {
	e := newEnv(t)
	other := paid("cs_other")
	other["metadata"] = map[string]any{}
	if code := e.event(t, "evt_other", "checkout.session.completed", other); code != 200 {
		t.Fatalf("webhook: %d", code)
	}
	if sold, _ := e.store.LicensesSold(context.Background()); sold != 0 {
		t.Fatalf("another product's checkout created %d licenses", sold)
	}
}

var keyPattern = regexp.MustCompile(`tp_live_[a-z2-7]{52}`)

func TestPurchaseRevealRefundAndDispute(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if code := e.event(t, "evt_1", "checkout.session.completed", paid("cs_1")); code != 200 {
		t.Fatalf("webhook: %d", code)
	}
	if code := e.event(t, "evt_1", "checkout.session.completed", paid("cs_1")); code != 200 {
		t.Fatalf("replay: %d", code)
	}
	if sold, _ := e.store.LicensesSold(ctx); sold != 1 {
		t.Fatalf("a replayed event created %d licenses", sold)
	}
	emails := e.mail.wait(t, 1)
	key := keyPattern.FindString(emails[0])
	if key == "" || !strings.HasPrefix(emails[0], "Buyer@Example.com|") {
		t.Fatalf("email: %s", emails[0])
	}
	code, out := e.do(t, "GET", "/v1/checkout/result?session_id=cs_1", "", nil, nil)
	if code != 200 || out["key"] != key {
		t.Fatalf("reveal: %d %v", code, out)
	}
	if code, _ := e.do(t, "GET", "/v1/checkout/result?session_id=cs_1", "", nil, nil); code != 404 {
		t.Fatalf("the key must be shown only once, got %d", code)
	}
	if _, err := e.server.Auth.License(ctx, key); err != nil {
		t.Fatal(err)
	}
	e.event(t, "evt_2", "charge.dispute.created", map[string]any{"payment_intent": "pi_cs_1"})
	if _, err := e.server.Auth.License(ctx, key); !errors.Is(err, ErrRevoked) {
		t.Fatalf("a disputed license must be revoked, got %v", err)
	}
	e.event(t, "evt_3", "charge.dispute.closed", map[string]any{"payment_intent": "pi_cs_1", "status": "won"})
	if _, err := e.server.Auth.License(ctx, key); err != nil {
		t.Fatalf("a won dispute restores the license: %v", err)
	}
	e.event(t, "evt_4", "charge.refunded", map[string]any{"payment_intent": "pi_cs_1", "refunded": true})
	if _, err := e.server.Auth.License(ctx, key); !errors.Is(err, ErrRevoked) {
		t.Fatalf("a refunded license must be revoked, got %v", err)
	}
	payload := []byte(`{"id":"evt_5","type":"checkout.session.completed"}`)
	if code, _ := e.do(t, "POST", "/v1/stripe/webhook", "", payload, map[string]string{"Stripe-Signature": "t=1,v1=00"}); code != 400 {
		t.Fatalf("unsigned webhook: %d", code)
	}
}

func TestTiers(t *testing.T) {
	for sold, want := range map[int]int64{0: 4900, 24: 4900, 25: 7900, 74: 7900, 75: 12900, 500: 12900} {
		if got := TierFor(sold).PriceMinor; got != want {
			t.Errorf("TierFor(%d) = %d, want %d", sold, got, want)
		}
	}
}

func TestFeedAuthMachinesAndRate(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.event(t, "evt_1", "checkout.session.completed", paid("cs_1"))
	key := keyPattern.FindString(e.mail.wait(t, 1)[0])
	now := time.Now()
	e.server.Auth.Now = func() time.Time { return now }
	if _, err := e.server.Auth.Feed(ctx, "tp_live_wrong", "m1", "s1"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("wrong key: %v", err)
	}
	if _, err := e.server.Auth.Feed(ctx, key, "m1", "s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.server.Auth.Feed(ctx, key, "m1", "s1"); err != nil {
		t.Fatalf("later pages of the same sync are free: %v", err)
	}
	var limited *RateLimited
	if _, err := e.server.Auth.Feed(ctx, key, "m1", "s2"); !errors.As(err, &limited) || limited.RetryAfter <= 0 {
		t.Fatalf("a second sync within 15 minutes: %v", err)
	}
	for _, m := range []string{"m2", "m3"} {
		if _, err := e.server.Auth.Feed(ctx, key, m, "s-"+m); err != nil {
			t.Fatalf("%s: %v", m, err)
		}
	}
	if _, err := e.server.Auth.Feed(ctx, key, "m4", "s-m4"); !errors.Is(err, ErrTooManyMachines) {
		t.Fatalf("a fourth machine: %v", err)
	}
}

func TestMagicLinkSessionAndRotation(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.event(t, "evt_1", "checkout.session.completed", paid("cs_1"))
	oldKey := keyPattern.FindString(e.mail.wait(t, 1)[0])
	if code, _ := e.do(t, "POST", "/v1/license/link", "", map[string]string{"email": "nobody@example.com"}, nil); code != 200 {
		t.Fatalf("unknown emails get the same answer: %d", code)
	}
	if code, _ := e.do(t, "POST", "/v1/license/link", "", map[string]string{"email": "buyer@example.com"}, nil); code != 200 {
		t.Fatal(code)
	}
	emails := e.mail.wait(t, 2)
	token := regexp.MustCompile(`token=([a-z2-7]+)`).FindStringSubmatch(emails[1])[1]
	code, out := e.do(t, "POST", "/v1/license/session", "", map[string]string{"token": token}, nil)
	if code != 200 {
		t.Fatalf("session: %d %v", code, out)
	}
	if code, _ := e.do(t, "POST", "/v1/license/session", "", map[string]string{"token": token}, nil); code != 401 {
		t.Fatalf("a link works once, got %d", code)
	}
	session := "Bearer " + out["session"].(string)
	licenses := out["licenses"].([]any)
	id := licenses[0].(map[string]any)["id"].(string)
	code, rotated := e.do(t, "POST", "/v1/license/"+id+"/rotate", session, nil, nil)
	newKey, _ := rotated["key"].(string)
	if code != 200 || !keyPattern.MatchString(newKey) {
		t.Fatalf("rotate: %d %v", code, rotated)
	}
	if _, err := e.server.Auth.License(ctx, oldKey); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("the old key must stop working after rotation")
	}
	if code, _ := e.do(t, "POST", "/v1/license/"+id+"/rotate", "Bearer nope", nil, nil); code != 401 {
		t.Fatalf("rotation without a session: %d", code)
	}
}

func TestCheckoutUsesTheCurrentTierPrice(t *testing.T) {
	e := newEnv(t)
	var form map[string][]string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		form = r.PostForm
		if r.Header.Get("Authorization") != "Bearer sk_test_x" {
			w.WriteHeader(401)
			return
		}
		_, _ = w.Write([]byte(`{"id":"cs_new","url":"https://checkout.stripe.com/c/pay/cs_new"}`))
	}))
	defer fake.Close()
	e.server.Stripe = Stripe{SecretKey: "sk_test_x", BaseURL: fake.URL}
	code, out := e.do(t, "POST", "/v1/checkout", "", nil, nil)
	if code != 200 || out["url"] != "https://checkout.stripe.com/c/pay/cs_new" {
		t.Fatalf("checkout: %d %v", code, out)
	}
	if form["mode"][0] != "payment" || form["line_items[0][price_data][unit_amount]"][0] != "4900" ||
		!strings.Contains(form["success_url"][0], "{CHECKOUT_SESSION_ID}") {
		t.Fatalf("stripe form: %v", form)
	}
}
