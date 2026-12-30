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
	result   model.AdapterResult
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
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(3)
	for i, source := range s.adapters {
		i, source := i, source
		group.Go(func() error {
			started := time.Now()
			result, err := source.Fetch(groupCtx, time.Now().In(s.loc))
			outcomes[i] = fetchOutcome{result: result, err: err, duration: time.Since(started)}
			return nil
		})
	}
	_ = group.Wait()

	details := make([]model.RunDetail, 0, len(s.adapters))
	totalJobs := 0
	companiesOK := 0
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
			slog.Warn("company sync failed", "company", definition.ID, "error", outcome.err)
			details = append(details, detail)
			continue
		}

		normalized := domain.NormalizeCategories(outcome.result.RawCategories, outcome.result.TotalJobs)
		snapshot := model.CompanySnapshot{
			CompanyID:        definition.ID,
			CompanyName:      definition.Name,
			SnapshotDate:     model.DateIn(startedAt, s.loc),
			FetchedAt:        model.NormalizeTime(time.Now(), s.loc),
			TotalJobs:        outcome.result.TotalJobs,
			Categories:       normalized,
			RawCategories:    outcome.result.RawCategories,
			RecruitmentTypes: outcome.result.RecruitmentTypes,
			Locations:        outcome.result.Locations,
			SampleJobs:       outcome.result.SampleJobs,
			Status:           model.SnapshotStatusOK,
			RunID:            run.ID,
		}
		if err := s.store.SaveSnapshot(snapshot); err != nil {
			detail.Error = err.Error()
			errorParts = append(errorParts, fmt.Sprintf("%s: %v", definition.Name, err))
			slog.Error("save snapshot failed", "company", definition.ID, "error", err)
			details = append(details, detail)
			continue
		}
		detail.OK = true
		detail.TotalJobs = snapshot.TotalJobs
		companiesOK++
		totalJobs += snapshot.TotalJobs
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
