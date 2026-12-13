package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

type License struct {
	ID            string     `json:"id"`
	Email         string     `json:"-"`
	PriceMinor    int64      `json:"priceMinor"`
	Currency      string     `json:"currency"`
	PaymentIntent string     `json:"-"`
	CreatedAt     time.Time  `json:"createdAt"`
	RevokedAt     *time.Time `json:"revokedAt,omitempty"`
}

type Machine struct {
	Hash      string    `json:"id"`
	FirstSeen time.Time `json:"firstSeen"`
	LastSeen  time.Time `json:"lastSeen"`
	ActiveNow bool      `json:"active"`
}

type NewLicense struct {
	ID              string
	KeyHash         string
	Email           string
	PriceMinor      int64
	Currency        string
	CheckoutSession string
	PaymentIntent   string
	RevealCipher    []byte
	RevealUntil     time.Time
}

var ErrAlreadyExists = errors.New("already exists")

func (s *Store) CreateLicense(ctx context.Context, l NewLicense) error {
	_, err := s.write.ExecContext(ctx, `INSERT INTO licenses (id, key_hash, email, price_minor, currency, checkout_session,
			payment_intent, reveal_ciphertext, reveal_expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?)`,
		l.ID, l.KeyHash, l.Email, l.PriceMinor, l.Currency, l.CheckoutSession, l.PaymentIntent, l.RevealCipher,
		unixMilli(l.RevealUntil), unixMilli(s.now()))
	if err != nil && isUniqueViolation(err) {
		return ErrAlreadyExists
	}
	return err
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func (s *Store) LicensesSold(ctx context.Context) (int, error) {
	var n int
	err := s.read.QueryRowContext(ctx, `SELECT count(*) FROM licenses`).Scan(&n)
	return n, err
}

func scanLicense(row interface{ Scan(...any) error }) (License, error) {
	var l License
	var created int64
	var revoked sql.NullInt64
	var pi sql.NullString
	err := row.Scan(&l.ID, &l.Email, &l.PriceMinor, &l.Currency, &pi, &created, &revoked)
	l.PaymentIntent = pi.String
	l.CreatedAt = time.UnixMilli(created).UTC()
	l.RevokedAt = timeFromMilli(revoked)
	return l, err
}

const licenseColumns = `id, email, price_minor, currency, payment_intent, created_at, revoked_at`

func (s *Store) LicenseByKeyHash(ctx context.Context, keyHash string) (License, error) {
	l, err := scanLicense(s.read.QueryRowContext(ctx, `SELECT `+licenseColumns+` FROM licenses WHERE key_hash = ?`, keyHash))
	if errors.Is(err, sql.ErrNoRows) {
		return License{}, ErrNotFound
	}
	return l, err
}

func (s *Store) LicensesByEmail(ctx context.Context, email string) ([]License, error) {
	rows, err := s.read.QueryContext(ctx, `SELECT `+licenseColumns+` FROM licenses WHERE email = ? ORDER BY created_at`, email)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []License
	for rows.Next() {
		l, err := scanLicense(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Store) TakeReveal(ctx context.Context, checkoutSession string) ([]byte, error) {
	var cipher []byte
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT reveal_ciphertext FROM licenses
			WHERE checkout_session = ? AND reveal_ciphertext IS NOT NULL AND reveal_expires_at > ?`,
			checkoutSession, unixMilli(s.now())).Scan(&cipher)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE licenses SET reveal_ciphertext = NULL, reveal_expires_at = NULL WHERE checkout_session = ?`, checkoutSession)
		return err
	})
	return cipher, err
}

func (s *Store) RotateLicenseKey(ctx context.Context, id, email, newKeyHash string) error {
	res, err := s.write.ExecContext(ctx, `UPDATE licenses SET key_hash = ? WHERE id = ? AND email = ? AND revoked_at IS NULL`, newKeyHash, id, email)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetLicenseRevoked(ctx context.Context, paymentIntent string, revoked bool, reason string) (int, error) {
	var res sql.Result
	var err error
	if revoked {
		res, err = s.write.ExecContext(ctx, `UPDATE licenses SET revoked_at = ?, revoked_reason = ? WHERE payment_intent = ? AND revoked_at IS NULL`,
			unixMilli(s.now()), reason, paymentIntent)
	} else {
		res, err = s.write.ExecContext(ctx, `UPDATE licenses SET revoked_at = NULL, revoked_reason = NULL WHERE payment_intent = ? AND revoked_reason = 'dispute'`,
			paymentIntent)
	}
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

type MachineCheck struct {
	ActiveMachines int
	KnownMachine   bool
	LastSyncStart  *time.Time
	LastSyncID     string
}

func (s *Store) CheckMachine(ctx context.Context, licenseID, machineHash string, activeWindow time.Duration) (MachineCheck, error) {
	var c MachineCheck
	since := unixMilli(s.now().Add(-activeWindow))
	if err := s.read.QueryRowContext(ctx, `SELECT count(*) FROM license_machines WHERE license_id = ? AND last_seen_at >= ? AND machine_hash <> ?`,
		licenseID, since, machineHash).Scan(&c.ActiveMachines); err != nil {
		return c, err
	}
	var started sql.NullInt64
	var syncID sql.NullString
	err := s.read.QueryRowContext(ctx, `SELECT last_sync_started_at, last_sync_id FROM license_machines WHERE license_id = ? AND machine_hash = ?`,
		licenseID, machineHash).Scan(&started, &syncID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return c, nil
	case err != nil:
		return c, err
	}
	c.KnownMachine, c.LastSyncStart, c.LastSyncID = true, timeFromMilli(started), syncID.String
	return c, nil
}

func (s *Store) TouchMachine(ctx context.Context, licenseID, machineHash, syncID string, newSync bool) error {
	now := unixMilli(s.now())
	if newSync {
		_, err := s.write.ExecContext(ctx, `INSERT INTO license_machines (license_id, machine_hash, first_seen_at, last_seen_at, last_sync_started_at, last_sync_id)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (license_id, machine_hash) DO UPDATE SET last_seen_at = excluded.last_seen_at,
				last_sync_started_at = excluded.last_sync_started_at, last_sync_id = excluded.last_sync_id`,
			licenseID, machineHash, now, now, now, syncID)
		return err
	}
	_, err := s.write.ExecContext(ctx, `UPDATE license_machines SET last_seen_at = ? WHERE license_id = ? AND machine_hash = ?`, now, licenseID, machineHash)
	return err
}

func (s *Store) Machines(ctx context.Context, licenseID string, activeWindow time.Duration) ([]Machine, error) {
	rows, err := s.read.QueryContext(ctx, `SELECT machine_hash, first_seen_at, last_seen_at FROM license_machines WHERE license_id = ? ORDER BY last_seen_at DESC`, licenseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cutoff := s.now().Add(-activeWindow)
	var out []Machine
	for rows.Next() {
		var m Machine
		var first, last int64
		if err := rows.Scan(&m.Hash, &first, &last); err != nil {
			return nil, err
		}
		m.FirstSeen, m.LastSeen = time.UnixMilli(first).UTC(), time.UnixMilli(last).UTC()
		m.ActiveNow = m.LastSeen.After(cutoff)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) RemoveMachine(ctx context.Context, licenseID, email, machineHash string) error {
	res, err := s.write.ExecContext(ctx, `DELETE FROM license_machines WHERE machine_hash = ? AND license_id IN
		(SELECT id FROM licenses WHERE id = ? AND email = ?)`, machineHash, licenseID, email)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CreateToken(ctx context.Context, kind, tokenHash, email string, ttl time.Duration) error {
	_, err := s.write.ExecContext(ctx, `INSERT INTO magic_links (token_hash, kind, email, expires_at) VALUES (?, ?, ?, ?)`,
		tokenHash, kind, email, unixMilli(s.now().Add(ttl)))
	return err
}

func (s *Store) ConsumeToken(ctx context.Context, kind, tokenHash string) (string, error) {
	var email string
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `UPDATE magic_links SET used_at = ? WHERE token_hash = ? AND kind = ? AND used_at IS NULL AND expires_at > ?
			RETURNING email`, unixMilli(s.now()), tokenHash, kind, unixMilli(s.now())).Scan(&email)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	return email, err
}

func (s *Store) TokenEmail(ctx context.Context, kind, tokenHash string) (string, error) {
	var email string
	err := s.read.QueryRowContext(ctx, `SELECT email FROM magic_links WHERE token_hash = ? AND kind = ? AND expires_at > ?`,
		tokenHash, kind, unixMilli(s.now())).Scan(&email)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return email, err
}

func (s *Store) RecordStripeEvent(ctx context.Context, id, eventType string) (bool, error) {
	res, err := s.write.ExecContext(ctx, `INSERT INTO stripe_events (id, type, received_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`,
		id, eventType, unixMilli(s.now()))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (s *Store) PurgeExpiredTokens(ctx context.Context) error {
	_, err := s.write.ExecContext(ctx, `DELETE FROM magic_links WHERE expires_at < ?`, unixMilli(s.now().Add(-24*time.Hour)))
	return err
}
