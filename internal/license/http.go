package license

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/mail"
	"strings"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"
	"golang.org/x/time/rate"
	"tadpole.work/tadpole/internal/store"
)

const (
	linkTTL    = 15 * time.Minute
	sessionTTL = 30 * time.Minute
	maxBody    = 1 << 20
)

type Server struct {
	Store      *store.Store
	Auth       *Authenticator
	Sealer     *Sealer
	Stripe     Stripe
	WebhookKey string
	Mailer     Mailer
	SiteURL    string
	TrustProxy bool
	Log        *slog.Logger

	limiterMu sync.Mutex
	limiters  map[string]*rate.Limiter
}

func (s *Server) Register(mux *http.ServeMux) {
	mux.Handle("GET /v1/pricing", s.cors(s.limited(s.pricing)))
	mux.Handle("POST /v1/checkout", s.cors(s.limited(s.checkout)))
	mux.Handle("GET /v1/checkout/result", s.cors(s.limited(s.checkoutResult)))
	mux.HandleFunc("POST /v1/stripe/webhook", s.webhook)
	mux.Handle("POST /v1/license/link", s.cors(s.limited(s.sendLink)))
	mux.Handle("POST /v1/license/session", s.cors(s.limited(s.openSession)))
	mux.Handle("GET /v1/license", s.cors(s.limited(s.withSession(s.listLicenses))))
	mux.Handle("POST /v1/license/{id}/rotate", s.cors(s.limited(s.withSession(s.rotate))))
	mux.Handle("POST /v1/license/{id}/machines/{machine}/remove", s.cors(s.limited(s.withSession(s.removeMachine))))
	mux.Handle("OPTIONS /v1/", s.cors(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })))
}

func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" && origin == strings.TrimRight(s.SiteURL, "/") {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Vary", "Origin")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) clientIP(r *http.Request) string {
	if s.TrustProxy {
		if ip := r.Header.Get("CF-Connecting-IP"); ip != "" {
			return ip
		}
		if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
			ip, _, _ := strings.Cut(fwd, ",")
			return strings.TrimSpace(ip)
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) allow(key string, perMinute int) bool {
	s.limiterMu.Lock()
	defer s.limiterMu.Unlock()
	if s.limiters == nil {
		s.limiters = map[string]*rate.Limiter{}
	}
	l, ok := s.limiters[key]
	if !ok {
		l = rate.NewLimiter(rate.Limit(float64(perMinute)/60), perMinute)
		s.limiters[key] = l
	}
	return l.Allow()
}

func (s *Server) limited(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.allow("ip:"+s.clientIP(r), 30) {
			writeError(w, http.StatusTooManyRequests, "too many requests; slow down")
			return
		}
		next(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBody))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func (s *Server) pricing(w http.ResponseWriter, r *http.Request) {
	sold, err := s.Store.LicensesSold(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "pricing is unavailable")
		return
	}
	writeJSON(w, http.StatusOK, TierFor(sold))
}

func (s *Server) checkout(w http.ResponseWriter, r *http.Request) {
	sold, err := s.Store.LicensesSold(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "checkout is unavailable")
		return
	}
	site := strings.TrimRight(s.SiteURL, "/")
	session, err := s.Stripe.CreateCheckout(r.Context(), TierFor(sold), site+"/license/success?session_id={CHECKOUT_SESSION_ID}", site+"/#pricing")
	if err != nil {
		s.Log.Error("create checkout session", "err", err)
		writeError(w, http.StatusBadGateway, "checkout is unavailable; try again shortly")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": session.URL})
}

func (s *Server) checkoutResult(w http.ResponseWriter, r *http.Request) {
	sealed, err := s.Store.TakeReveal(r.Context(), r.URL.Query().Get("session_id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not ready yet, or already shown; your key is also in your email")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the key")
		return
	}
	key, err := s.Sealer.Open(sealed)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load the key")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"key": key})
}

func (s *Server) webhook(w http.ResponseWriter, r *http.Request) {
	payload, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		writeError(w, http.StatusBadRequest, "unreadable body")
		return
	}
	if err := VerifySignature(payload, r.Header.Get("Stripe-Signature"), s.WebhookKey, time.Now()); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var ev Event
	if err := json.Unmarshal(payload, &ev); err != nil || ev.ID == "" {
		writeError(w, http.StatusBadRequest, "not a Stripe event")
		return
	}
	if err := s.handleEvent(r.Context(), ev); err != nil {
		s.Log.Error("stripe event", "event", ev.ID, "type", ev.Type, "err", err)
		writeError(w, http.StatusInternalServerError, "event not processed; Stripe will retry")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"received": true})
}

func (s *Server) handleEvent(ctx context.Context, ev Event) error {
	switch ev.Type {
	case "checkout.session.completed":
		var o checkoutCompleted
		if err := json.Unmarshal(ev.Data.Object, &o); err != nil {
			return err
		}
		if o.PaymentStatus != "paid" || o.Metadata["product"] != checkoutProduct {
			return s.markProcessed(ctx, ev)
		}
		if err := s.issue(ctx, o); err != nil {
			return err
		}
	case "charge.refunded":
		var o chargeRefunded
		if err := json.Unmarshal(ev.Data.Object, &o); err != nil {
			return err
		}
		if o.Refunded {
			if _, err := s.Store.SetLicenseRevoked(ctx, o.PaymentIntent, true, "refund"); err != nil {
				return err
			}
		}
	case "charge.dispute.created":
		var o dispute
		if err := json.Unmarshal(ev.Data.Object, &o); err != nil {
			return err
		}
		if _, err := s.Store.SetLicenseRevoked(ctx, o.PaymentIntent, true, "dispute"); err != nil {
			return err
		}
	case "charge.dispute.closed":
		var o dispute
		if err := json.Unmarshal(ev.Data.Object, &o); err != nil {
			return err
		}
		if o.Status == "won" {
			if _, err := s.Store.SetLicenseRevoked(ctx, o.PaymentIntent, false, ""); err != nil {
				return err
			}
		}
	}
	return s.markProcessed(ctx, ev)
}

func (s *Server) markProcessed(ctx context.Context, ev Event) error {
	_, err := s.Store.RecordStripeEvent(ctx, ev.ID, ev.Type)
	return err
}

func (s *Server) issue(ctx context.Context, o checkoutCompleted) error {
	key := NewKey()
	err := s.Store.CreateLicense(ctx, store.NewLicense{
		ID: "l_" + strings.ToLower(ulid.Make().String()), KeyHash: Hash(key), Email: strings.ToLower(o.CustomerDetails.Email),
		PriceMinor: o.AmountTotal, Currency: strings.ToUpper(o.Currency), CheckoutSession: o.ID, PaymentIntent: o.PaymentIntent,
		RevealCipher: s.Sealer.Seal(key), RevealUntil: time.Now().Add(revealTTL),
	})
	if errors.Is(err, store.ErrAlreadyExists) {
		return nil
	}
	if err != nil {
		return err
	}
	site := strings.TrimRight(s.SiteURL, "/")
	text := "Thanks for buying the tadpole feed.\n\nYour license key:\n\n  " + key +
		"\n\nTo use it, run:\n\n  tadpole sync --key " + key +
		"\n\nKeep this email. You can rotate the key or manage your machines at " + site + "/license\n"
	if err := s.Mailer.Send(ctx, o.CustomerDetails.Email, "Your tadpole license key", text); err != nil {
		s.Log.Error("send license email", "err", err)
	}
	return nil
}

type emailRequest struct {
	Email string `json:"email"`
}

func (s *Server) sendLink(w http.ResponseWriter, r *http.Request) {
	var req emailRequest
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "send {\"email\": \"...\"}")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if _, err := mail.ParseAddress(email); err != nil {
		writeError(w, http.StatusBadRequest, "that is not an email address")
		return
	}
	if s.allow("email:"+email, 3) {
		go s.mailLinkIfLicensed(context.WithoutCancel(r.Context()), email)
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "if this email bought a license, a sign-in link is on its way"})
}

func (s *Server) mailLinkIfLicensed(ctx context.Context, email string) {
	licenses, err := s.Store.LicensesByEmail(ctx, email)
	if err != nil || len(licenses) == 0 {
		return
	}
	token := NewToken()
	if err := s.Store.CreateToken(ctx, "link", Hash(token), email, linkTTL); err != nil {
		s.Log.Error("create sign-in link", "err", err)
		return
	}
	link := strings.TrimRight(s.SiteURL, "/") + "/license?token=" + token
	text := "Open this link within 15 minutes to manage your tadpole license:\n\n  " + link + "\n\nIf you did not ask for it, ignore this email.\n"
	if err := s.Mailer.Send(ctx, email, "Your tadpole sign-in link", text); err != nil {
		s.Log.Error("send sign-in link", "err", err)
	}
}

type licenseView struct {
	store.License
	Machines []store.Machine `json:"machines"`
}

func (s *Server) views(ctx context.Context, email string) ([]licenseView, error) {
	licenses, err := s.Store.LicensesByEmail(ctx, email)
	if err != nil {
		return nil, err
	}
	out := []licenseView{}
	for _, l := range licenses {
		machines, err := s.Store.Machines(ctx, l.ID, MachineWindow)
		if err != nil {
			return nil, err
		}
		if machines == nil {
			machines = []store.Machine{}
		}
		out = append(out, licenseView{License: l, Machines: machines})
	}
	return out, nil
}

type tokenRequest struct {
	Token string `json:"token"`
}

func (s *Server) openSession(w http.ResponseWriter, r *http.Request) {
	var req tokenRequest
	if err := decode(r, &req); err != nil || req.Token == "" {
		writeError(w, http.StatusBadRequest, "send {\"token\": \"...\"}")
		return
	}
	email, err := s.Store.ConsumeToken(r.Context(), "link", Hash(req.Token))
	if err != nil {
		writeError(w, http.StatusUnauthorized, "this link has expired or was already used; ask for a new one")
		return
	}
	session := NewToken()
	if err := s.Store.CreateToken(r.Context(), "session", Hash(session), email, sessionTTL); err != nil {
		writeError(w, http.StatusInternalServerError, "could not sign in")
		return
	}
	views, err := s.views(r.Context(), email)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load licenses")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session": session, "licenses": views})
}

type sessionHandler func(w http.ResponseWriter, r *http.Request, email string)

func (s *Server) withSession(next sessionHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		email, err := s.Store.TokenEmail(r.Context(), "session", Hash(strings.TrimSpace(token)))
		if !ok || err != nil {
			writeError(w, http.StatusUnauthorized, "signed out; request a new link")
			return
		}
		next(w, r, email)
	}
}

func (s *Server) listLicenses(w http.ResponseWriter, r *http.Request, email string) {
	views, err := s.views(r.Context(), email)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load licenses")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"licenses": views})
}

func (s *Server) rotate(w http.ResponseWriter, r *http.Request, email string) {
	key := NewKey()
	if err := s.Store.RotateLicenseKey(r.Context(), r.PathValue("id"), email, Hash(key)); err != nil {
		writeError(w, http.StatusNotFound, "no active license with that id on this account")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"key": key})
}

func (s *Server) removeMachine(w http.ResponseWriter, r *http.Request, email string) {
	if err := s.Store.RemoveMachine(r.Context(), r.PathValue("id"), email, r.PathValue("machine")); err != nil {
		writeError(w, http.StatusNotFound, "no such machine on this account")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"removed": true})
}
