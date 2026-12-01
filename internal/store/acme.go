package store

import (
	"context"
	"database/sql"
	"time"
)

// ChallengeIntent is a DNS-01 challenge record adad is about to create, or created, at its DNS
// provider: kept open until the record's deletion is confirmed.
type ChallengeIntent struct {
	ID, Host, ZoneID, RecordName, TXTValue, OrderURL string
	RecordID                                         string // "" until the create call answered
	State                                            string // open or closed
	CreatedAt, ClosedAt, NextCleanupAt               string // "" while unset
	CleanupAttempts                                  int
}

// OpenChallengeIntent records an intent, open, before the record is created.
func (s *Store) OpenChallengeIntent(ctx context.Context, in ChallengeIntent, at time.Time) error {
	return s.write(ctx, "", func(tx *Tx) error {
		_, err := tx.tx.ExecContext(ctx, "INSERT INTO acme_challenge_intents(id,host,zone_id,record_name,txt_value,order_url,state,created_at,cleanup_attempts) VALUES(?,?,?,?,?,?,'open',?,0)",
			in.ID, in.Host, in.ZoneID, in.RecordName, in.TXTValue, in.OrderURL, stamp(at))
		return err
	})
}

// SetChallengeRecord adds the provider's record id to an open intent.
func (s *Store) SetChallengeRecord(ctx context.Context, id, recordID string) error {
	return s.write(ctx, "", func(tx *Tx) error {
		res, err := tx.tx.ExecContext(ctx, "UPDATE acme_challenge_intents SET record_id=? WHERE id=? AND state='open'", recordID, id)
		return requireRootChange(res, err, ErrNotFound)
	})
}

// DeferChallengeCleanup counts a failed cleanup of an open intent and sets when it is tried again.
func (s *Store) DeferChallengeCleanup(ctx context.Context, id string, next time.Time) error {
	return s.write(ctx, "", func(tx *Tx) error {
		res, err := tx.tx.ExecContext(ctx, "UPDATE acme_challenge_intents SET cleanup_attempts=cleanup_attempts+1, next_cleanup_at=? WHERE id=? AND state='open'", stamp(next), id)
		return requireRootChange(res, err, ErrNotFound)
	})
}

// CloseChallengeIntent closes an open intent once its record's deletion is confirmed.
func (s *Store) CloseChallengeIntent(ctx context.Context, id string, at time.Time) error {
	return s.write(ctx, "", func(tx *Tx) error {
		res, err := tx.tx.ExecContext(ctx, "UPDATE acme_challenge_intents SET state='closed', closed_at=? WHERE id=? AND state='open'", stamp(at), id)
		return requireRootChange(res, err, ErrNotFound)
	})
}

// OpenChallengeIntents lists the open intents in the order they were recorded.
func (s *Store) OpenChallengeIntents(ctx context.Context) ([]ChallengeIntent, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,host,zone_id,record_name,txt_value,order_url,record_id,state,created_at,closed_at,cleanup_attempts,next_cleanup_at FROM acme_challenge_intents WHERE state='open' ORDER BY rowid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChallengeIntent{}
	for rows.Next() {
		var in ChallengeIntent
		var record, closed, next sql.NullString
		if err := rows.Scan(&in.ID, &in.Host, &in.ZoneID, &in.RecordName, &in.TXTValue, &in.OrderURL, &record, &in.State, &in.CreatedAt, &closed, &in.CleanupAttempts, &next); err != nil {
			return nil, err
		}
		in.RecordID, in.ClosedAt, in.NextCleanupAt = record.String, closed.String, next.String
		out = append(out, in)
	}
	return out, rows.Err()
}
