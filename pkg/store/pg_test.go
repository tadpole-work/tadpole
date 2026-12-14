package store

import "testing"

func TestRebind(t *testing.T) {
	tests := map[string]string{
		`SELECT 1`:                                            `SELECT 1`,
		`WHERE a = ? AND b IN (?, ?)`:                         `WHERE a = $1 AND b IN ($2, $3)`,
		`WHERE a = '?' AND b = ?`:                             `WHERE a = '?' AND b = $1`,
		`WHERE a = 'it''s ?' AND b = ? AND "c?" = ?`:          `WHERE a = 'it''s ?' AND b = $1 AND "c?" = $2`,
		`INSERT INTO t (a) VALUES (?) ON CONFLICT DO NOTHING`: `INSERT INTO t (a) VALUES ($1) ON CONFLICT DO NOTHING`,
	}
	for in, want := range tests {
		if got := rebind(in); got != want {
			t.Errorf("rebind(%q) = %q, want %q", in, got, want)
		}
	}
}
