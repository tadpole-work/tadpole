package license

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"tadpole.work/tadpole/internal/store"
)

const (
	KeyPrefix         = "tp_live_"
	MaxMachines       = 3
	MachineWindow     = 30 * 24 * time.Hour
	SyncInterval      = 15 * time.Minute
	revealTTL         = time.Hour
	firstTierSize     = 25
	secondTierSize    = 50
	firstTierPrice    = 4900
	secondTierPrice   = 7900
	standardTierPrice = 12900
	Currency          = "GBP"
)

var (
	ErrUnauthorized    = errors.New("unknown license key")
	ErrRevoked         = errors.New("this license was revoked after a refund or dispute")
	ErrTooManyMachines = fmt.Errorf("this license is active on %d machines already; deactivate one at tadpole.work/license", MaxMachines)
	keyEncoding        = base32.StdEncoding.WithPadding(base32.NoPadding)
)

type RateLimited struct{ RetryAfter time.Duration }

func (r *RateLimited) Error() string {
	return fmt.Sprintf("syncing too often; try again in %s", r.RetryAfter.Round(time.Second))
}

func NewKey() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return KeyPrefix + strings.ToLower(keyEncoding.EncodeToString(b))
}

func Hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func NewToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return strings.ToLower(keyEncoding.EncodeToString(b))
}

type Tier struct {
	PriceMinor     int64  `json:"priceMinor"`
	Currency       string `json:"currency"`
	RemainingHere  int    `json:"remainingAtThisPrice,omitempty"`
	NextPriceMinor int64  `json:"nextPriceMinor,omitempty"`
}

func TierFor(sold int) Tier {
	switch {
	case sold < firstTierSize:
		return Tier{PriceMinor: firstTierPrice, Currency: Currency, RemainingHere: firstTierSize - sold, NextPriceMinor: secondTierPrice}
	case sold < firstTierSize+secondTierSize:
		return Tier{PriceMinor: secondTierPrice, Currency: Currency, RemainingHere: firstTierSize + secondTierSize - sold, NextPriceMinor: standardTierPrice}
	default:
		return Tier{PriceMinor: standardTierPrice, Currency: Currency}
	}
}

type Sealer struct{ aead cipher.AEAD }

func NewSealer(serverSecret string) (*Sealer, error) {
	key := sha256.Sum256([]byte("tadpole-reveal\x00" + serverSecret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Sealer{aead: aead}, nil
}

func (s *Sealer) Seal(plain string) []byte {
	nonce := make([]byte, s.aead.NonceSize())
	_, _ = rand.Read(nonce)
	return s.aead.Seal(nonce, nonce, []byte(plain), nil)
}

func (s *Sealer) Open(sealed []byte) (string, error) {
	n := s.aead.NonceSize()
	if len(sealed) < n {
		return "", errors.New("sealed value is too short")
	}
	plain, err := s.aead.Open(nil, sealed[:n], sealed[n:], nil)
	return string(plain), err
}

type Authenticator struct {
	Store  *store.Store
	Secret string
	Now    func() time.Time
}

func (a *Authenticator) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *Authenticator) MachineHash(licenseID, machineID string) string {
	mac := hmac.New(sha256.New, []byte(a.Secret))
	mac.Write([]byte(licenseID + "\x00" + machineID))
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

func (a *Authenticator) License(ctx context.Context, key string) (store.License, error) {
	if !strings.HasPrefix(key, KeyPrefix) {
		return store.License{}, ErrUnauthorized
	}
	l, err := a.Store.LicenseByKeyHash(ctx, Hash(key))
	if errors.Is(err, store.ErrNotFound) {
		return store.License{}, ErrUnauthorized
	}
	if err != nil {
		return store.License{}, err
	}
	if l.RevokedAt != nil {
		return store.License{}, ErrRevoked
	}
	return l, nil
}

func (a *Authenticator) Feed(ctx context.Context, key, machineID, syncID string) (store.License, error) {
	l, err := a.License(ctx, key)
	if err != nil {
		return l, err
	}
	if machineID == "" || syncID == "" {
		return l, errors.New("X-Tadpole-Machine and X-Tadpole-Sync headers are required")
	}
	machine := a.MachineHash(l.ID, machineID)
	check, err := a.Store.CheckMachine(ctx, l.ID, machine, MachineWindow)
	if err != nil {
		return l, err
	}
	if !check.KnownMachine && check.ActiveMachines >= MaxMachines {
		return l, ErrTooManyMachines
	}
	newSync := syncID != check.LastSyncID
	if newSync && check.LastSyncStart != nil {
		if wait := SyncInterval - a.now().Sub(*check.LastSyncStart); wait > 0 {
			return l, &RateLimited{RetryAfter: wait}
		}
	}
	return l, a.Store.TouchMachine(ctx, l.ID, machine, syncID, newSync)
}
