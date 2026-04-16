package leaderboard

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

type SyncRunRepository struct {
	db *sql.DB
}

func NewSyncRunRepository(db *sql.DB) *SyncRunRepository {
	return &SyncRunRepository{db: db}
}

func (r *SyncRunRepository) Start(ctx context.Context, jobName string) (int64, error) {
	var id int64

	err := r.db.QueryRowContext(ctx, `
		INSERT INTO sync_runs (job_name, status, started_at)
		VALUES ($1, 'running', NOW())
		RETURNING id
	`, jobName).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("start sync run: %w", err)
	}

	return id, nil
}

func (r *SyncRunRepository) MarkSuccess(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE sync_runs
		SET status = 'success',
		    finished_at = NOW(),
		    error_message = NULL
		WHERE id = $1
	`, id)
	if err != nil {
		return fmt.Errorf("mark sync success: %w", err)
	}

	return nil
}

func (r *SyncRunRepository) MarkFailed(ctx context.Context, id int64, errorMessage string) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE sync_runs
		SET status = 'failed',
		    finished_at = NOW(),
		    error_message = $2
		WHERE id = $1
	`, id, errorMessage)
	if err != nil {
		return fmt.Errorf("mark sync failed: %w", err)
	}

	return nil
}

type SyncRun struct {
	ID           int64
	JobName      string
	Status       string
	ErrorMessage sql.NullString
	StartedAt    time.Time
	FinishedAt   sql.NullTime
}

func (r *SyncRunRepository) GetRecent(ctx context.Context, limit int) ([]SyncRun, error) {
	if limit <= 0 {
		limit = 10
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT id, job_name, status, error_message, started_at, finished_at
		FROM sync_runs
		ORDER BY started_at DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("get recent sync runs: %w", err)
	}
	defer rows.Close()

	runs := make([]SyncRun, 0, limit)

	for rows.Next() {
		var run SyncRun
		err := rows.Scan(
			&run.ID,
			&run.JobName,
			&run.Status,
			&run.ErrorMessage,
			&run.StartedAt,
			&run.FinishedAt,
		)
		if err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return runs, nil
}
