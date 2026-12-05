package store

import (
	"context"
)

// ReconcileOrphanRuns reconciles rows left running by a previous process. It is
// called once at startup (single-instance deployment) so a crash/restart cannot
// leave a task silently "running" forever.
func (s *Store) ReconcileOrphanRuns(ctx context.Context) (tasks int64, sessions int64, err error) {
	type result struct{ tasks, sessions int64 }
	r, err := retryValue(ctx, func(ctx context.Context) (result, error) {
		var out result
		tag, err := s.pool.Exec(ctx, `
			UPDATE sessions
			SET status = 'failed', error = 'server restarted while session was active', ended_at = now()
			WHERE status IN ('starting','running')`)
		if err != nil {
			return out, mapErr(err)
		}
		out.sessions = tag.RowsAffected()
		tag, err = s.pool.Exec(ctx, `
			UPDATE tasks
			SET status = 'stalled',
			    error = 'server restarted while task was active; inspect logs and resume',
			    finished_at = now()
			WHERE status IN ('running','planning','awaiting_approval') AND finished_at IS NULL`)
		if err != nil {
			return out, mapErr(err)
		}
		out.tasks = tag.RowsAffected()
		return out, nil
	})
	if err != nil {
		return 0, 0, err
	}
	return r.tasks, r.sessions, nil
}
