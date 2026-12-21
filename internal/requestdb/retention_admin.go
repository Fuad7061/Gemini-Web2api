package requestdb

import (
	"context"
	"time"
)

// PruneLogs deletes stored request, usage rollup, and log entries older than keepDays.
// When keepDays <= 0, all retained log and usage rows are deleted immediately.
// Runs incremental_vacuum afterwards so disk space is reclaimed cleanly.
func (s *Store) PruneLogs(ctx context.Context, keepDays int) (int64, error) {
	var cutoffMs int64
	if keepDays > 0 {
		cutoffMs = time.Now().Add(-time.Duration(keepDays) * 24 * time.Hour).UnixMilli()
	}

	var deleted int64
	queries := []struct {
		all    string
		before string
	}{
		{`DELETE FROM requests`, `DELETE FROM requests WHERE time < ?`},
		{`DELETE FROM hours`, `DELETE FROM hours WHERE start < ?`},
		{`DELETE FROM days`, `DELETE FROM days WHERE start < ?`},
		{`DELETE FROM logs`, `DELETE FROM logs WHERE time < ?`},
	}

	for _, q := range queries {
		var (
			res interface{ RowsAffected() (int64, error) }
			err error
		)
		if keepDays <= 0 {
			res, err = s.db.ExecContext(ctx, q.all)
		} else {
			res, err = s.db.ExecContext(ctx, q.before, cutoffMs)
		}
		if err != nil {
			continue
		}
		if n, err := res.RowsAffected(); err == nil {
			deleted += n
		}
	}

	_ = reclaim(ctx, s.db)
	return deleted, nil
}
