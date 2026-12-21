package requestdb

import (
	"context"
	"sort"
)

// ModelAccountStat summarizes succeeded and failed requests for a (model, account) pair
// including guest sessions (e.g. guest-1, guest-2).
type ModelAccountStat struct {
	Model     string `json:"model"`
	Account   string `json:"account"`
	Succeeded int64  `json:"succeeded"`
	Failed    int64  `json:"failed"`
	Total     int64  `json:"total"`
	LastAtMs  int64  `json:"last_at_ms"`
}

// ModelAccountStats aggregates succeeded and failed counts from the requests ledger
// since sinceMs (Unix milliseconds). Zero returns all retained rows.
func (s *Store) ModelAccountStats(ctx context.Context, sinceMs int64, resetAt func(model, account string) int64) ([]ModelAccountStat, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT model, account, status, state, time
		FROM requests
		WHERE time >= ? AND model != ''
		ORDER BY time DESC
	`, sinceMs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type key struct{ model, account string }
	agg := make(map[key]*ModelAccountStat)
	for rows.Next() {
		var model, account, state string
		var status int
		var atMs int64
		if err := rows.Scan(&model, &account, &status, &state, &atMs); err != nil {
			return nil, err
		}
		if account == "" {
			account = "unknown"
		}
		if resetAt != nil {
			if cutoff := resetAt(model, account); cutoff > 0 && atMs < cutoff {
				continue
			}
		}
		k := key{model: model, account: account}
		entry, ok := agg[k]
		if !ok {
			entry = &ModelAccountStat{Model: model, Account: account}
			agg[k] = entry
		}
		if status >= 200 && status < 300 && state == "completed" {
			entry.Succeeded++
		} else {
			entry.Failed++
		}
		entry.Total++
		if atMs > entry.LastAtMs {
			entry.LastAtMs = atMs
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	result := make([]ModelAccountStat, 0, len(agg))
	for _, entry := range agg {
		result = append(result, *entry)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Model != result[j].Model {
			return result[i].Model < result[j].Model
		}
		return result[i].Account < result[j].Account
	})
	return result, nil
}
