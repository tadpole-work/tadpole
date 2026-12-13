package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type AppState string

const (
	Draft            AppState = "draft"
	AwaitingApproval AppState = "awaiting_approval"
	Approved         AppState = "approved"
	Submitting       AppState = "submitting"
	Submitted        AppState = "submitted"
	NeedsHuman       AppState = "needs_human"
	Failed           AppState = "failed"
	Unknown          AppState = "unknown"
	Discarded        AppState = "discarded"
	FormChanged      AppState = "form_changed"
)

const (
	duplicateWindow = 30 * 24 * time.Hour
	HardDailyCap    = 50
)

var (
	ErrDuplicateApplication = errors.New("already applied, or applying, to this job or the same role at this company in the last 30 days")
	ErrDailyCap             = errors.New("daily application cap reached; it resets at midnight")
	ErrWrongState           = errors.New("application is not in the expected state")
)

type Application struct {
	ID          string            `json:"id"`
	JobID       string            `json:"jobId"`
	CompanyID   string            `json:"companyId"`
	Company     string            `json:"company"`
	Title       string            `json:"title"`
	ATS         string            `json:"ats"`
	ApplyURL    string            `json:"applyUrl"`
	State       AppState          `json:"state"`
	FormSchema  json.RawMessage   `json:"formSchema"`
	SchemaHash  string            `json:"schemaHash"`
	Answers     map[string]any    `json:"answers"`
	Consents    map[string]string `json:"consents"`
	Detail      string            `json:"detail,omitempty"`
	Outcome     string            `json:"outcome,omitempty"`
	CreatedAt   time.Time         `json:"createdAt"`
	UpdatedAt   time.Time         `json:"updatedAt"`
	ApprovedAt  *time.Time        `json:"approvedAt,omitempty"`
	AttemptedAt *time.Time        `json:"attemptedAt,omitempty"`
	SubmittedAt *time.Time        `json:"submittedAt,omitempty"`
}

type NewApplication struct {
	ID         string
	JobID      string
	ATS        string
	ApplyURL   string
	FormSchema json.RawMessage
	SchemaHash string
	Answers    map[string]any
}

func TitleKey(title string) string {
	return strings.Join(strings.Fields(strings.ToLower(title)), " ")
}

func (s *Store) CreateApplication(ctx context.Context, a NewApplication) error {
	answers, err := json.Marshal(nonNilMap(a.Answers))
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		now := s.now()
		var companyID, title string
		if err := tx.QueryRowContext(ctx, `SELECT company_id, title FROM jobs WHERE id = ?`, a.JobID).Scan(&companyID, &title); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if err := checkDuplicate(ctx, tx, "", a.JobID, companyID, TitleKey(title), now); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO applications (id, job_id, company_id, title_key, ats, apply_url, state,
				form_schema, schema_hash, answers, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, 'draft', ?, ?, ?, ?, ?)`,
			a.ID, a.JobID, companyID, TitleKey(title), a.ATS, a.ApplyURL, string(a.FormSchema), a.SchemaHash,
			string(answers), unixMilli(now), unixMilli(now))
		return err
	})
}

func checkDuplicate(ctx context.Context, tx *sql.Tx, exceptID, jobID, companyID, titleKey string, now time.Time) error {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM applications
		WHERE id <> ? AND state NOT IN ('discarded', 'failed')
			AND (job_id = ? OR (company_id = ? AND title_key = ? AND created_at >= ?))`,
		exceptID, jobID, companyID, titleKey, unixMilli(now.Add(-duplicateWindow))).Scan(&n)
	if err != nil {
		return err
	}
	if n > 0 {
		return ErrDuplicateApplication
	}
	return nil
}

func (s *Store) QueueApplication(ctx context.Context, id string, answers map[string]any) error {
	encoded, err := json.Marshal(nonNilMap(answers))
	if err != nil {
		return err
	}
	return s.transition(ctx, id, []AppState{Draft, AwaitingApproval, FormChanged}, AwaitingApproval,
		`answers = ?, detail = NULL`, string(encoded))
}

func (s *Store) ReplaceSchema(ctx context.Context, id string, schema json.RawMessage, hash, detail string) error {
	return s.transition(ctx, id, []AppState{Submitting}, FormChanged,
		`form_schema = ?, schema_hash = ?, detail = ?`, string(schema), hash, detail)
}

func (s *Store) ApproveApplication(ctx context.Context, id string, consents map[string]string) error {
	encoded, err := json.Marshal(consents)
	if err != nil {
		return err
	}
	return s.transition(ctx, id, []AppState{AwaitingApproval}, Approved, `consents = ?, approved_at = ?`,
		string(encoded), unixMilli(s.now()))
}

func (s *Store) DiscardApplication(ctx context.Context, id string) error {
	return s.transition(ctx, id, []AppState{Draft, AwaitingApproval, Approved, NeedsHuman, FormChanged}, Discarded, ``)
}

func (s *Store) FinishSubmission(ctx context.Context, id string, state AppState, detail string) error {
	switch state {
	case Submitted:
		return s.transition(ctx, id, []AppState{Submitting}, Submitted, `detail = ?, submitted_at = ?`, detail, unixMilli(s.now()))
	case NeedsHuman, Failed, Unknown:
		return s.transition(ctx, id, []AppState{Submitting}, state, `detail = ?`, detail)
	default:
		return fmt.Errorf("%s is not a submission result", state)
	}
}

func (s *Store) ResolveUnknown(ctx context.Context, id string, wasSubmitted bool) error {
	if wasSubmitted {
		return s.transition(ctx, id, []AppState{Unknown}, Submitted, `detail = 'confirmed by the user', submitted_at = attempted_at`)
	}
	return s.transition(ctx, id, []AppState{Unknown}, Failed, `detail = 'the user confirmed it was not sent'`)
}

func (s *Store) MarkOutcome(ctx context.Context, id, outcome string) error {
	switch outcome {
	case "interviewing", "offer", "rejected", "withdrawn":
	default:
		return fmt.Errorf("outcome must be interviewing, offer, rejected or withdrawn")
	}
	res, err := s.write.ExecContext(ctx, `UPDATE applications SET outcome = ?, updated_at = ? WHERE id = ? AND state = 'submitted'`,
		outcome, unixMilli(s.now()), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: only submitted applications can have an outcome", ErrWrongState)
	}
	return nil
}

func (s *Store) transition(ctx context.Context, id string, from []AppState, to AppState, set string, args ...any) error {
	fromJSON, _ := json.Marshal(from)
	assignments := "state = ?, updated_at = ?"
	if set != "" {
		assignments += ", " + set
	}
	all := append([]any{string(to), unixMilli(s.now())}, args...)
	all = append(all, id, string(fromJSON))
	res, err := s.write.ExecContext(ctx, `UPDATE applications SET `+assignments+`
		WHERE id = ? AND state IN (SELECT value FROM json_each(?))`, all...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w (wanted one of %v)", ErrWrongState, from)
	}
	return nil
}

func (s *Store) ClaimNextApproved(ctx context.Context, dailyCap int) (*Application, error) {
	dailyCap = min(max(dailyCap, 1), HardDailyCap)
	var claimed string
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		now := s.now()
		var id, jobID, companyID, titleKey string
		err := tx.QueryRowContext(ctx, `SELECT id, job_id, company_id, title_key FROM applications
			WHERE state = 'approved' ORDER BY approved_at LIMIT 1`).Scan(&id, &jobID, &companyID, &titleKey)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var today int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM applications
			WHERE state IN ('submitting', 'submitted', 'unknown') AND attempted_at >= ?`,
			unixMilli(startOfDay(now))).Scan(&today); err != nil {
			return err
		}
		if today >= dailyCap {
			return ErrDailyCap
		}
		if err := checkDuplicate(ctx, tx, id, jobID, companyID, titleKey, now); err != nil {
			_, _ = tx.ExecContext(ctx, `UPDATE applications SET state = 'failed', detail = ?, updated_at = ? WHERE id = ?`,
				err.Error(), unixMilli(now), id)
			return nil
		}
		res, err := tx.ExecContext(ctx, `UPDATE applications SET state = 'submitting', attempted_at = ?, updated_at = ?
			WHERE id = ? AND state = 'approved'`, unixMilli(now), unixMilli(now), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 1 {
			claimed = id
		}
		return nil
	})
	if err != nil || claimed == "" {
		return nil, err
	}
	a, err := s.GetApplication(ctx, claimed)
	return &a, err
}

func startOfDay(t time.Time) time.Time {
	y, m, d := t.Local().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
}

func (s *Store) RecoverInterruptedSubmissions(ctx context.Context) (int, error) {
	res, err := s.write.ExecContext(ctx, `UPDATE applications SET state = 'unknown', updated_at = ?,
			detail = 'tadpole stopped during submission; check your email or the employer site'
		WHERE state = 'submitting'`, unixMilli(s.now()))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

const applicationColumns = `a.id, a.job_id, a.company_id, c.name, j.title, a.ats, a.apply_url, a.state, a.form_schema,
	a.schema_hash, a.answers, a.consents, COALESCE(a.detail, ''), COALESCE(a.outcome, ''), a.created_at, a.updated_at,
	a.approved_at, a.attempted_at, a.submitted_at`

const applicationJoins = ` FROM applications a JOIN jobs j ON j.id = a.job_id JOIN companies c ON c.id = a.company_id`

func scanApplication(row interface{ Scan(...any) error }) (Application, error) {
	var a Application
	var schema, answers, consents string
	var created, updated int64
	var approved, attempted, submitted sql.NullInt64
	if err := row.Scan(&a.ID, &a.JobID, &a.CompanyID, &a.Company, &a.Title, &a.ATS, &a.ApplyURL, &a.State, &schema,
		&a.SchemaHash, &answers, &consents, &a.Detail, &a.Outcome, &created, &updated, &approved, &attempted, &submitted); err != nil {
		return a, err
	}
	a.FormSchema = json.RawMessage(schema)
	if err := json.Unmarshal([]byte(answers), &a.Answers); err != nil {
		return a, err
	}
	if err := json.Unmarshal([]byte(consents), &a.Consents); err != nil {
		return a, err
	}
	a.CreatedAt, a.UpdatedAt = time.UnixMilli(created).UTC(), time.UnixMilli(updated).UTC()
	a.ApprovedAt, a.AttemptedAt, a.SubmittedAt = timeFromMilli(approved), timeFromMilli(attempted), timeFromMilli(submitted)
	return a, nil
}

func (s *Store) GetApplication(ctx context.Context, id string) (Application, error) {
	a, err := scanApplication(s.read.QueryRowContext(ctx, `SELECT `+applicationColumns+applicationJoins+` WHERE a.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Application{}, ErrNotFound
	}
	return a, err
}

func (s *Store) ListApplications(ctx context.Context, states []AppState, limit int) ([]Application, error) {
	encoded, _ := json.Marshal(states)
	rows, err := s.read.QueryContext(ctx, `SELECT `+applicationColumns+applicationJoins+`
		WHERE (? = 'null' OR ? = '[]' OR a.state IN (SELECT value FROM json_each(?)))
		ORDER BY a.updated_at DESC LIMIT ?`, string(encoded), string(encoded), string(encoded), max(limit, 1))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Application
	for rows.Next() {
		a, err := scanApplication(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func nonNilMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func (s *Store) SetSubmittingDetail(ctx context.Context, id, detail string) error {
	_, err := s.write.ExecContext(ctx, `UPDATE applications SET detail = ?, updated_at = ? WHERE id = ? AND state = 'submitting'`,
		detail, unixMilli(s.now()), id)
	return err
}
