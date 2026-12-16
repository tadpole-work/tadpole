package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"tadpole.work/tadpole/pkg/embed"
)

type EmbedCandidate struct {
	ID, Text, ContentHash string
}

func (s *Store) JobsNeedingVectors(ctx context.Context, model string, limit int) ([]EmbedCandidate, error) {
	rows, err := s.read.QueryContext(ctx, `SELECT j.id, j.title, c.name, substr(j.description_md, 1, 4000), j.content_hash
		FROM jobs j JOIN companies c ON c.id = j.company_id LEFT JOIN job_vectors v ON v.job_id = j.id
		WHERE j.status = 'open' AND j.duplicate_of IS NULL
			AND (v.job_id IS NULL OR v.model <> ? OR v.content_hash <> j.content_hash)
		LIMIT ?`, model, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EmbedCandidate
	for rows.Next() {
		var c EmbedCandidate
		var title, company, description string
		if err := rows.Scan(&c.ID, &title, &company, &description, &c.ContentHash); err != nil {
			return nil, err
		}
		c.Text = embed.JobText(title, company, description)
		out = append(out, c)
	}
	return out, rows.Err()
}

type VectorItem struct {
	JobID, ContentHash string
	Vector             []byte
}

func (s *Store) SaveVectors(ctx context.Context, model string, items []VectorItem) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		now := unixMilli(s.now())
		for _, it := range items {
			if _, err := tx.ExecContext(ctx, `INSERT INTO job_vectors (job_id, model, content_hash, vec) VALUES (?, ?, ?, ?)
				ON CONFLICT (job_id) DO UPDATE SET model = excluded.model, content_hash = excluded.content_hash, vec = excluded.vec`,
				it.JobID, model, it.ContentHash, it.Vector); err != nil {
				return err
			}
			if s.recordChanges {
				if _, err := tx.ExecContext(ctx, `INSERT INTO job_changes (job_id, op, observed_at) VALUES (?, 'upsert', ?)`, it.JobID, now); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (s *Store) VectorModels(ctx context.Context) (map[string]int, error) {
	rows, err := s.read.QueryContext(ctx, `SELECT model, count(*) FROM job_vectors GROUP BY model`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var model string
		var n int
		if err := rows.Scan(&model, &n); err != nil {
			return nil, err
		}
		out[model] = n
	}
	return out, rows.Err()
}

type vectorCache struct {
	mu       sync.Mutex
	model    string
	count    int
	maxRowID int64
	loadedAt time.Time
	ids      []string
	vecs     [][]byte
}

const vectorCacheTTL = 10 * time.Minute

func (s *Store) vectors(ctx context.Context, model string) ([]string, [][]byte, error) {
	c := &s.vectorCache
	c.mu.Lock()
	defer c.mu.Unlock()
	var count int
	var maxRowID int64
	if err := s.read.QueryRowContext(ctx, `SELECT count(*), COALESCE(max(rowid), 0) FROM job_vectors WHERE model = ?`, model).Scan(&count, &maxRowID); err != nil {
		return nil, nil, err
	}
	if c.model == model && c.count == count && c.maxRowID == maxRowID && time.Since(c.loadedAt) < vectorCacheTTL {
		return c.ids, c.vecs, nil
	}
	rows, err := s.read.QueryContext(ctx, `SELECT v.job_id, v.vec FROM job_vectors v JOIN jobs j ON j.id = v.job_id
		WHERE v.model = ? AND j.status = 'open' AND j.duplicate_of IS NULL`, model)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var ids []string
	var vecs [][]byte
	for rows.Next() {
		var id string
		var vec []byte
		if err := rows.Scan(&id, &vec); err != nil {
			return nil, nil, err
		}
		ids, vecs = append(ids, id), append(vecs, vec)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	c.model, c.count, c.maxRowID, c.loadedAt, c.ids, c.vecs = model, count, maxRowID, time.Now(), ids, vecs
	return ids, vecs, nil
}

func (s *Store) nearest(ctx context.Context, model string, query []byte, k int) ([]string, error) {
	ids, vecs, err := s.vectors(ctx, model)
	if err != nil {
		return nil, err
	}
	type scored struct {
		id    string
		score int32
	}
	all := make([]scored, len(ids))
	for i := range ids {
		all[i] = scored{ids[i], embed.Dot(query, vecs[i])}
	}
	slices.SortFunc(all, func(a, b scored) int { return int(b.score - a.score) })
	out := make([]string, 0, min(k, len(all)))
	for _, s := range all[:min(k, len(all))] {
		out = append(out, s.id)
	}
	return out, nil
}

func (s *Store) Similarities(ctx context.Context, model string, query []byte, jobIDs []string) (map[string]int32, error) {
	ids, vecs, err := s.vectors(ctx, model)
	if err != nil {
		return nil, err
	}
	wanted := make(map[string]bool, len(jobIDs))
	for _, id := range jobIDs {
		wanted[id] = true
	}
	out := make(map[string]int32, len(jobIDs))
	for i, id := range ids {
		if wanted[id] {
			out[id] = embed.Dot(query, vecs[i])
		}
	}
	return out, nil
}

func (s *Store) JobVectors(ctx context.Context, model string, jobIDs []string) (map[string][]byte, error) {
	if len(jobIDs) == 0 {
		return nil, nil
	}
	ids, err := json.Marshal(jobIDs)
	if err != nil {
		return nil, err
	}
	rows, err := s.read.QueryContext(ctx, `SELECT job_id, vec FROM job_vectors WHERE model = ? AND job_id IN (`+jsonValues(s.pg, "?")+`)`, model, string(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string][]byte, len(jobIDs))
	for rows.Next() {
		var id string
		var vec []byte
		if err := rows.Scan(&id, &vec); err != nil {
			return nil, err
		}
		out[id] = vec
	}
	return out, rows.Err()
}
