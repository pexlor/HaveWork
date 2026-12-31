package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"recruitpulse/internal/adapter"
	"recruitpulse/internal/domain"
	"recruitpulse/internal/model"
	"recruitpulse/internal/store"
)

// SyncService coordinates all company adapters and persists snapshots.
type SyncService struct {
	store    *store.Store
	adapters []adapter.Adapter
	loc      *time.Location

	mu      sync.Mutex
	running bool
}

func NewSyncService(st *store.Store, adapters []adapter.Adapter, loc *time.Location) *SyncService {
	if loc == nil {
		loc = time.Local
	}
	return &SyncService{store: st, adapters: adapters, loc: loc}
}

// Trigger starts a sync in the background. The second return value is false
// when another sync is already running.
func (s *SyncService) Trigger(trigger string) (model.SyncRun, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.running {
		active, err := s.store.ActiveRun()
		if err != nil {
			return model.SyncRun{}, false, err
		}
		if active != nil {
			return *active, false, nil
		}
		return model.SyncRun{}, false, fmt.Errorf("sync already running")
	}

	active, err := s.store.ActiveRun()
	if err != nil {
		return model.SyncRun{}, false, err
	}
	if active != nil {
		return *active, false, nil
	}

	startedAt := time.Now()
	run, err := s.store.CreateRun(trigger, len(s.adapters), startedAt)
	if err != nil {
		return model.SyncRun{}, false, err
	}
	s.running = true
	go s.execute(run, startedAt)
	return run, true, nil
}

type fetchOutcome struct {
	err      error
	duration time.Duration
}

func (s *SyncService) execute(run model.SyncRun, startedAt time.Time) {
	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	outcomes := make([]fetchOutcome, len(s.adapters))
	var mu sync.Mutex
	totalJobs := 0
	companiesOK := 0
	companiesCompleted := 0
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(len(s.adapters))
	for i, source := range s.adapters {
		i, source := i, source
		group.Go(func() error {
			started := time.Now()
			result, err := source.Fetch(groupCtx, time.Now().In(s.loc))
			duration := time.Since(started)
			definition := source.Definition()
			outcome := fetchOutcome{err: err, duration: duration}
			outcomes[i] = outcome

			if err != nil {
				slog.Warn("company sync failed", "company", definition.ID, "error", err)
				mu.Lock()
				companiesCompleted++
				s.updateRunProgress(run.ID, totalJobs, companiesOK, companiesCompleted, model.RunDetail{
					CompanyID:   definition.ID,
					CompanyName: definition.Name,
					DurationMs:  duration.Milliseconds(),
					Error:       err.Error(),
				})
				mu.Unlock()
				return nil
			}

			normalized := domain.NormalizeCategories(result.RawCategories, result.TotalJobs)
			snapshot := model.CompanySnapshot{
				CompanyID:        definition.ID,
				CompanyName:      definition.Name,
				SnapshotDate:     model.DateIn(startedAt, s.loc),
				FetchedAt:        model.NormalizeTime(time.Now(), s.loc),
				TotalJobs:        result.TotalJobs,
				Categories:       normalized,
				RawCategories:    result.RawCategories,
				RecruitmentTypes: result.RecruitmentTypes,
				Locations:        result.Locations,
				SampleJobs:       result.SampleJobs,
				Status:           model.SnapshotStatusOK,
				RunID:            run.ID,
			}
			if saveErr := s.store.SaveSnapshot(snapshot); saveErr != nil {
				outcome.err = saveErr
				slog.Error("save snapshot failed", "company", definition.ID, "error", saveErr)
				mu.Lock()
				companiesCompleted++
				s.updateRunProgress(run.ID, totalJobs, companiesOK, companiesCompleted, model.RunDetail{
					CompanyID:   definition.ID,
					CompanyName: definition.Name,
					DurationMs:  duration.Milliseconds(),
					Error:       saveErr.Error(),
				})
				mu.Unlock()
				return nil
			}

			mu.Lock()
			totalJobs += result.TotalJobs
			companiesOK++
			companiesCompleted++
			detail := model.RunDetail{
				CompanyID:   definition.ID,
				CompanyName: definition.Name,
				OK:          true,
				TotalJobs:   result.TotalJobs,
				DurationMs:  duration.Milliseconds(),
			}
			s.updateRunProgress(run.ID, totalJobs, companiesOK, companiesCompleted, detail)
			mu.Unlock()
			outcomes[i] = outcome
			return nil
		})
	}
	_ = group.Wait()

	details := make([]model.RunDetail, 0, len(s.adapters))
	var errorParts []string
	for i, source := range s.adapters {
		definition := source.Definition()
		outcome := outcomes[i]
		detail := model.RunDetail{
			CompanyID:   definition.ID,
			CompanyName: definition.Name,
			DurationMs:  outcome.duration.Milliseconds(),
		}
		if outcome.err != nil {
			detail.Error = outcome.err.Error()
			errorParts = append(errorParts, fmt.Sprintf("%s: %v", definition.Name, outcome.err))
			details = append(details, detail)
			continue
		}
		details = append(details, detail)
	}

	status := model.RunStatusSuccess
	switch {
	case companiesOK == 0:
		status = model.RunStatusFailed
	case companiesOK < len(s.adapters):
		status = model.RunStatusPartial
	}
	if len(s.adapters) == 0 {
		status = model.RunStatusFailed
		errorParts = append(errorParts, "未配置任何招聘数据源")
	}
	finishedAt := time.Now()
	if err := s.store.FinishRun(run.ID, status, startedAt, finishedAt, totalJobs, companiesOK, len(s.adapters), strings.Join(errorParts, "; "), details); err != nil {
		slog.Error("finish sync run failed", "run_id", run.ID, "error", err)
	}
	slog.Info("sync run finished", "run_id", run.ID, "status", status, "companies_ok", companiesOK, "total_jobs", totalJobs, "duration", finishedAt.Sub(startedAt))
}

func (s *SyncService) updateRunProgress(runID int64, totalJobs, companiesOK, companiesCompleted int, detail model.RunDetail) {
	if err := s.store.UpdateRunProgress(runID, totalJobs, companiesOK, companiesCompleted, detail); err != nil {
		slog.Error("update sync progress failed", "run_id", runID, "company", detail.CompanyID, "error", err)
	}
}
