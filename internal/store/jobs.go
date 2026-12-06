package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/samuelloranger/jellymetrics/internal/ports"
)

// StatusRunning is the status written by StartJob.
const StatusRunning = "running"

// StartJob records a running job and returns its bookkeeping row.
func (s *Store) StartJob(ctx context.Context, jobType string, startedAt time.Time) (ports.JobRun, error) {
	if jobType == "" {
		return ports.JobRun{}, errors.New("store: job type is required")
	}
	if startedAt.IsZero() {
		startedAt = time.Now().UTC()
	}
	job := ports.JobRun{
		ID:        newID(),
		JobType:   jobType,
		Status:    StatusRunning,
		StartedAt: startedAt.UTC(),
	}
	_, err := s.write.ExecContext(ctx, `
		INSERT INTO job_runs (id, job_type, status, started_at, metadata_json)
		VALUES (?, ?, ?, ?, '{}')`,
		job.ID, job.JobType, job.Status, formatTime(job.StartedAt))
	if err != nil {
		return ports.JobRun{}, fmt.Errorf("store: start job %q: %w", jobType, err)
	}
	return job, nil
}

// FinishJob closes a job run. Finishing an unknown job returns ports.ErrNotFound.
func (s *Store) FinishJob(ctx context.Context, id, status string, finishedAt time.Time, jobErr string) error {
	if id == "" {
		return errors.New("store: job id is required")
	}
	if status == "" {
		return errors.New("store: job status is required")
	}
	if finishedAt.IsZero() {
		finishedAt = time.Now().UTC()
	}
	result, err := s.write.ExecContext(ctx, `
		UPDATE job_runs
		SET status = ?, finished_at = ?, error = ?
		WHERE id = ?`,
		status, formatTime(finishedAt), nullString(jobErr), id)
	if err != nil {
		return fmt.Errorf("store: finish job %q: %w", id, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: count finished job %q: %w", id, err)
	}
	if affected == 0 {
		return ports.ErrNotFound
	}
	return nil
}

// ListJobRuns returns the most recent runs, newest first, optionally filtered to
// one job type when jobType is not empty. status and sync handlers use it.
func (s *Store) ListJobRuns(ctx context.Context, jobType string, limit int) ([]ports.JobRun, error) {
	if limit <= 0 {
		limit = 20
	}
	query := `SELECT id, job_type, status, started_at, finished_at, error
	          FROM job_runs`
	args := []any{}
	if jobType != "" {
		query += ` WHERE job_type = ?`
		args = append(args, jobType)
	}
	query += ` ORDER BY started_at DESC, rowid DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.read.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list job runs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var runs []ports.JobRun
	for rows.Next() {
		var (
			run        ports.JobRun
			finishedAt sql.NullString
			jobErr     sql.NullString
			startedAt  string
		)
		if err := rows.Scan(&run.ID, &run.JobType, &run.Status, &startedAt, &finishedAt, &jobErr); err != nil {
			return nil, fmt.Errorf("store: scan job run: %w", err)
		}
		if run.StartedAt, err = parseTime(startedAt); err != nil {
			return nil, err
		}
		if run.FinishedAt, err = timePtr(finishedAt); err != nil {
			return nil, err
		}
		run.Error = stringPtr(jobErr)
		runs = append(runs, run)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate job runs: %w", err)
	}
	return runs, nil
}
