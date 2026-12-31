package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"recruitpulse/internal/model"
)

const scheduleKey = "schedule"

var migrations = []func(*sql.Tx) error{
	func(tx *sql.Tx) error {
		const sql = `ALTER TABLE sync_runs ADD COLUMN companies_completed INTEGER NOT NULL DEFAULT 0`
		_, err := tx.Exec(sql)
		if err != nil && !isColumnExistsError(err) {
			return err
		}
		return nil
	},
}

// Store wraps SQLite persistence for snapshots, sync runs, and settings.
type Store struct {
	db *sql.DB
}

// Open creates the database file if needed and applies the schema.
func Open(path string) (*Store, error) {
	if path == "" {
		path = "./data/recruitpulse.db"
	}
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create database directory: %w", err)
		}
	}
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	store := &Store{db: db}
	if err := store.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) migrate() error {
	const schema = `
CREATE TABLE IF NOT EXISTS settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS sync_runs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    trigger TEXT NOT NULL,
    status TEXT NOT NULL,
    started_at TEXT NOT NULL,
    finished_at TEXT,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    total_jobs INTEGER NOT NULL DEFAULT 0,
    companies_ok INTEGER NOT NULL DEFAULT 0,
    companies_total INTEGER NOT NULL DEFAULT 0,
    error_message TEXT NOT NULL DEFAULT '',
    details_json TEXT NOT NULL DEFAULT '[]'
);

CREATE TABLE IF NOT EXISTS snapshots (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    company_id TEXT NOT NULL,
    company_name TEXT NOT NULL,
    snapshot_date TEXT NOT NULL,
    fetched_at TEXT NOT NULL,
    total_jobs INTEGER NOT NULL DEFAULT 0,
    categories_json TEXT NOT NULL DEFAULT '[]',
    raw_categories_json TEXT NOT NULL DEFAULT '[]',
    recruitment_types_json TEXT NOT NULL DEFAULT '{}',
    locations_json TEXT NOT NULL DEFAULT '[]',
    sample_jobs_json TEXT NOT NULL DEFAULT '[]',
    status TEXT NOT NULL DEFAULT 'ok',
    error_message TEXT NOT NULL DEFAULT '',
    run_id INTEGER NOT NULL DEFAULT 0,
    UNIQUE(company_id, snapshot_date)
);

CREATE INDEX IF NOT EXISTS idx_snapshots_date ON snapshots(snapshot_date);
CREATE INDEX IF NOT EXISTS idx_snapshots_company_date ON snapshots(company_id, snapshot_date DESC);
CREATE INDEX IF NOT EXISTS idx_sync_runs_started ON sync_runs(started_at DESC);
`
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}
	for _, migration := range migrations {
		if err := s.applyMigration(migration); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) applyMigration(migration func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin database migration: %w", err)
	}
	defer tx.Rollback()
	if err := migration(tx); err != nil {
		return fmt.Errorf("apply database migration: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit database migration: %w", err)
	}
	return nil
}

func isColumnExistsError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "duplicate column")
}

// GetSchedule loads the daily schedule, returning the default when unset.
func (s *Store) GetSchedule() (model.Schedule, error) {
	schedule := model.Schedule{Hour: 9, Minute: 0, Timezone: model.DefaultTimezone}
	var raw string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, scheduleKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return schedule, nil
	}
	if err != nil {
		return schedule, fmt.Errorf("load schedule: %w", err)
	}
	if err := json.Unmarshal([]byte(raw), &schedule); err != nil {
		return schedule, fmt.Errorf("decode schedule: %w", err)
	}
	if schedule.Timezone == "" {
		schedule.Timezone = model.DefaultTimezone
	}
	return schedule, nil
}

// SetSchedule persists the daily schedule.
func (s *Store) SetSchedule(schedule model.Schedule) error {
	raw, err := json.Marshal(schedule)
	if err != nil {
		return fmt.Errorf("encode schedule: %w", err)
	}
	_, err = s.db.Exec(
		`INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		scheduleKey, string(raw), time.Now().UTC().Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("save schedule: %w", err)
	}
	return nil
}

// HasSnapshots reports whether at least one successful snapshot exists.
func (s *Store) HasSnapshots() (bool, error) {
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM snapshots WHERE status = ?`, model.SnapshotStatusOK).Scan(&count); err != nil {
		return false, fmt.Errorf("count snapshots: %w", err)
	}
	return count > 0, nil
}

// SaveSnapshot inserts or replaces a company's snapshot for a given date.
func (s *Store) SaveSnapshot(snapshot model.CompanySnapshot) error {
	categories, err := json.Marshal(snapshot.Categories)
	if err != nil {
		return err
	}
	rawCategories, err := json.Marshal(snapshot.RawCategories)
	if err != nil {
		return err
	}
	recruitmentTypes, err := json.Marshal(snapshot.RecruitmentTypes)
	if err != nil {
		return err
	}
	locations, err := json.Marshal(snapshot.Locations)
	if err != nil {
		return err
	}
	sampleJobs, err := json.Marshal(snapshot.SampleJobs)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
INSERT INTO snapshots (
    company_id, company_name, snapshot_date, fetched_at, total_jobs,
    categories_json, raw_categories_json, recruitment_types_json,
    locations_json, sample_jobs_json, status, error_message, run_id
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(company_id, snapshot_date) DO UPDATE SET
    company_name = excluded.company_name,
    fetched_at = excluded.fetched_at,
    total_jobs = excluded.total_jobs,
    categories_json = excluded.categories_json,
    raw_categories_json = excluded.raw_categories_json,
    recruitment_types_json = excluded.recruitment_types_json,
    locations_json = excluded.locations_json,
    sample_jobs_json = excluded.sample_jobs_json,
    status = excluded.status,
    error_message = excluded.error_message,
    run_id = excluded.run_id`,
		snapshot.CompanyID, snapshot.CompanyName, snapshot.SnapshotDate, snapshot.FetchedAt,
		snapshot.TotalJobs, string(categories), string(rawCategories), string(recruitmentTypes),
		string(locations), string(sampleJobs), snapshot.Status, snapshot.ErrorMessage, snapshot.RunID,
	)
	if err != nil {
		return fmt.Errorf("save snapshot for %s: %w", snapshot.CompanyID, err)
	}
	return nil
}

const snapshotColumns = `
    company_id, company_name, snapshot_date, fetched_at, total_jobs,
    categories_json, raw_categories_json, recruitment_types_json,
    locations_json, sample_jobs_json, status, error_message, run_id`

// LatestTwoPerCompany returns each company's latest snapshot and the snapshot
// immediately before it, keyed by company ID.
func (s *Store) LatestTwoPerCompany() (map[string]model.CompanySnapshot, map[string]model.CompanySnapshot, error) {
	query := fmt.Sprintf(`
SELECT %s FROM (
    SELECT %s, ROW_NUMBER() OVER (
        PARTITION BY company_id ORDER BY snapshot_date DESC, id DESC
    ) AS rn
    FROM snapshots
    WHERE status = ?
) WHERE rn <= 2`, snapshotColumns, snapshotColumns)
	rows, err := s.db.Query(query, model.SnapshotStatusOK)
	if err != nil {
		return nil, nil, fmt.Errorf("query latest snapshots: %w", err)
	}
	defer rows.Close()

	latest := make(map[string]model.CompanySnapshot)
	previous := make(map[string]model.CompanySnapshot)
	for rows.Next() {
		var snapshot model.CompanySnapshot
		var categories, rawCategories, recruitmentTypes, locations, sampleJobs string
		if err := rows.Scan(
			&snapshot.CompanyID, &snapshot.CompanyName, &snapshot.SnapshotDate, &snapshot.FetchedAt,
			&snapshot.TotalJobs, &categories, &rawCategories, &recruitmentTypes,
			&locations, &sampleJobs, &snapshot.Status, &snapshot.ErrorMessage, &snapshot.RunID,
		); err != nil {
			return nil, nil, fmt.Errorf("scan snapshot: %w", err)
		}
		decodeSnapshotJSON(&snapshot, categories, rawCategories, recruitmentTypes, locations, sampleJobs)
		if _, exists := latest[snapshot.CompanyID]; !exists {
			latest[snapshot.CompanyID] = snapshot
		} else {
			previous[snapshot.CompanyID] = snapshot
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate snapshots: %w", err)
	}
	return latest, previous, nil
}

// SnapshotsBetween returns successful snapshots within an inclusive date range.
func (s *Store) SnapshotsBetween(startDate, endDate string) ([]model.CompanySnapshot, error) {
	query := fmt.Sprintf(`SELECT %s FROM snapshots WHERE status = ? AND snapshot_date >= ? AND snapshot_date <= ? ORDER BY snapshot_date ASC, company_id ASC`, snapshotColumns)
	rows, err := s.db.Query(query, model.SnapshotStatusOK, startDate, endDate)
	if err != nil {
		return nil, fmt.Errorf("query snapshot range: %w", err)
	}
	defer rows.Close()

	var out []model.CompanySnapshot
	for rows.Next() {
		var snapshot model.CompanySnapshot
		var categories, rawCategories, recruitmentTypes, locations, sampleJobs string
		if err := rows.Scan(
			&snapshot.CompanyID, &snapshot.CompanyName, &snapshot.SnapshotDate, &snapshot.FetchedAt,
			&snapshot.TotalJobs, &categories, &rawCategories, &recruitmentTypes,
			&locations, &sampleJobs, &snapshot.Status, &snapshot.ErrorMessage, &snapshot.RunID,
		); err != nil {
			return nil, fmt.Errorf("scan snapshot: %w", err)
		}
		decodeSnapshotJSON(&snapshot, categories, rawCategories, recruitmentTypes, locations, sampleJobs)
		out = append(out, snapshot)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate snapshot range: %w", err)
	}
	return out, nil
}

func decodeSnapshotJSON(snapshot *model.CompanySnapshot, categories, rawCategories, recruitmentTypes, locations, sampleJobs string) {
	_ = json.Unmarshal([]byte(categories), &snapshot.Categories)
	_ = json.Unmarshal([]byte(rawCategories), &snapshot.RawCategories)
	_ = json.Unmarshal([]byte(recruitmentTypes), &snapshot.RecruitmentTypes)
	_ = json.Unmarshal([]byte(locations), &snapshot.Locations)
	_ = json.Unmarshal([]byte(sampleJobs), &snapshot.SampleJobs)
}

// CreateRun starts a sync run record.
func (s *Store) CreateRun(trigger string, companiesTotal int, startedAt time.Time) (model.SyncRun, error) {
	started := startedAt.UTC().Format(time.RFC3339)
	result, err := s.db.Exec(
		`INSERT INTO sync_runs (trigger, status, started_at, companies_total, details_json) VALUES (?, ?, ?, ?, '[]')`,
		trigger, model.RunStatusRunning, started, companiesTotal,
	)
	if err != nil {
		return model.SyncRun{}, fmt.Errorf("create sync run: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return model.SyncRun{}, fmt.Errorf("read sync run id: %w", err)
	}
	return model.SyncRun{
		ID: id, Trigger: trigger, Status: model.RunStatusRunning, StartedAt: started,
		CompaniesTotal: companiesTotal, Details: []model.RunDetail{},
	}, nil
}

// FinishRun writes the terminal state of a sync run.
func (s *Store) FinishRun(id int64, status string, startedAt, finishedAt time.Time, totalJobs, companiesOK, companiesTotal int, errorMessage string, details []model.RunDetail) error {
	if details == nil {
		details = []model.RunDetail{}
	}
	rawDetails, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
UPDATE sync_runs SET
    status = ?, finished_at = ?, duration_ms = ?, total_jobs = ?,
    companies_ok = ?, companies_completed = ?, companies_total = ?, error_message = ?, details_json = ?
WHERE id = ?`,
		status, finishedAt.UTC().Format(time.RFC3339), finishedAt.UnixMilli()-startedAt.UnixMilli(),
		totalJobs, companiesOK, companiesOK, companiesTotal, errorMessage, string(rawDetails), id,
	)
	if err != nil {
		return fmt.Errorf("finish sync run: %w", err)
	}
	return nil
}

// UpdateRunProgress persists one company outcome while the run is active.
func (s *Store) UpdateRunProgress(id int64, totalJobs, companiesOK, companiesCompleted int, detail model.RunDetail) error {
	run, err := s.GetRun(id)
	if err != nil {
		return err
	}
	if run == nil {
		return fmt.Errorf("sync run %d not found", id)
	}

	details := make([]model.RunDetail, len(run.Details), len(run.Details)+1)
	copy(details, run.Details)
	details = append(details, detail)
	rawDetails, err := json.Marshal(details)
	if err != nil {
		return err
	}

	_, err = s.db.Exec(`
UPDATE sync_runs SET total_jobs = ?, companies_ok = ?, companies_completed = ?, details_json = ? WHERE id = ?`,
		totalJobs, companiesOK, companiesCompleted, string(rawDetails), id,
	)
	if err != nil {
		return fmt.Errorf("update sync run progress: %w", err)
	}
	return nil
}

// MarkInterruptedRuns marks runs left in "running" state by a previous process.
func (s *Store) MarkInterruptedRuns(now time.Time) error {
	_, err := s.db.Exec(
		`UPDATE sync_runs SET status = ?, finished_at = ?, error_message = ? WHERE status = ?`,
		model.RunStatusFailed, now.UTC().Format(time.RFC3339), "服务重启，任务已中断", model.RunStatusRunning,
	)
	if err != nil {
		return fmt.Errorf("mark interrupted runs: %w", err)
	}
	return nil
}

// GetRun loads a single sync run.
func (s *Store) GetRun(id int64) (*model.SyncRun, error) {
	row := s.db.QueryRow(`SELECT id, trigger, status, started_at, finished_at, duration_ms, total_jobs, companies_ok, companies_completed, companies_total, error_message, details_json FROM sync_runs WHERE id = ?`, id)
	run, err := scanRun(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get sync run: %w", err)
	}
	return &run, nil
}

// ActiveRun returns the most recent running run, if any.
func (s *Store) ActiveRun() (*model.SyncRun, error) {
	row := s.db.QueryRow(`SELECT id, trigger, status, started_at, finished_at, duration_ms, total_jobs, companies_ok, companies_completed, companies_total, error_message, details_json FROM sync_runs WHERE status = ? ORDER BY id DESC LIMIT 1`, model.RunStatusRunning)
	run, err := scanRun(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get active run: %w", err)
	}
	return &run, nil
}

// LatestRun returns the most recent sync run, if any.
func (s *Store) LatestRun() (*model.SyncRun, error) {
	row := s.db.QueryRow(`SELECT id, trigger, status, started_at, finished_at, duration_ms, total_jobs, companies_ok, companies_completed, companies_total, error_message, details_json FROM sync_runs ORDER BY id DESC LIMIT 1`)
	run, err := scanRun(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get latest run: %w", err)
	}
	return &run, nil
}

// ListRuns returns the most recent sync runs.
func (s *Store) ListRuns(limit int) ([]model.SyncRun, error) {
	if limit <= 0 || limit > 100 {
		limit = 10
	}
	rows, err := s.db.Query(`SELECT id, trigger, status, started_at, finished_at, duration_ms, total_jobs, companies_ok, companies_completed, companies_total, error_message, details_json FROM sync_runs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("list sync runs: %w", err)
	}
	defer rows.Close()
	runs := make([]model.SyncRun, 0, limit)
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return nil, fmt.Errorf("scan sync run: %w", err)
		}
		runs = append(runs, run)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate sync runs: %w", err)
	}
	return runs, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanRun(row scanner) (model.SyncRun, error) {
	var run model.SyncRun
	var finishedAt sql.NullString
	var details string
	if err := row.Scan(
		&run.ID, &run.Trigger, &run.Status, &run.StartedAt, &finishedAt, &run.DurationMs,
		&run.TotalJobs, &run.CompaniesOK, &run.CompaniesCompleted, &run.CompaniesTotal, &run.ErrorMessage, &details,
	); err != nil {
		return run, err
	}
	if finishedAt.Valid {
		value := finishedAt.String
		run.FinishedAt = &value
	}
	if err := json.Unmarshal([]byte(details), &run.Details); err != nil || run.Details == nil {
		run.Details = []model.RunDetail{}
	}
	return run, nil
}
