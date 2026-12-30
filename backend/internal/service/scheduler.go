package service

import (
	"log/slog"
	"sync"
	"time"
	_ "time/tzdata"

	"recruitpulse/internal/model"
	"recruitpulse/internal/store"
)

// TriggerFunc starts a sync run and reports whether it was accepted.
type TriggerFunc func(trigger string) (model.SyncRun, bool, error)

// Scheduler runs the daily synchronization at the stored local time.
type Scheduler struct {
	store   *store.Store
	trigger TriggerFunc
	loc     *time.Location

	wake chan struct{}
	stop chan struct{}
	once sync.Once
	wg   sync.WaitGroup
}

func NewScheduler(st *store.Store, trigger TriggerFunc, loc *time.Location) *Scheduler {
	if loc == nil {
		loc = time.Local
	}
	return &Scheduler{
		store:   st,
		trigger: trigger,
		loc:     loc,
		wake:    make(chan struct{}, 1),
		stop:    make(chan struct{}),
	}
}

func (s *Scheduler) Start() {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.loop()
	}()
}

func (s *Scheduler) Stop() {
	s.once.Do(func() {
		close(s.stop)
	})
	s.wg.Wait()
}

// Wake asks the scheduler to reload the schedule and recompute the next run.
func (s *Scheduler) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Scheduler) loop() {
	for {
		schedule, err := s.store.GetSchedule()
		if err != nil {
			slog.Error("load schedule failed", "error", err)
			if !s.wait(time.Minute) {
				return
			}
			continue
		}
		next, err := NextRun(time.Now(), schedule, s.loc)
		if err != nil {
			slog.Error("calculate next sync failed", "error", err)
			if !s.wait(time.Minute) {
				return
			}
			continue
		}
		slog.Info("next scheduled sync", "at", next.In(s.loc).Format(time.RFC3339), "hour", schedule.Hour, "minute", schedule.Minute)
		timer := time.NewTimer(time.Until(next))
		select {
		case <-timer.C:
			if _, accepted, triggerErr := s.trigger("schedule"); triggerErr != nil {
				slog.Error("scheduled sync failed to start", "error", triggerErr)
			} else if !accepted {
				slog.Warn("scheduled sync skipped because another sync is running")
			}
		case <-s.wake:
			timer.Stop()
		case <-s.stop:
			timer.Stop()
			return
		}
	}
}

func (s *Scheduler) wait(duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-s.wake:
		return true
	case <-s.stop:
		return false
	}
}

// NextRun computes the next scheduled run strictly after now.
func NextRun(now time.Time, schedule model.Schedule, loc *time.Location) (time.Time, error) {
	if loc == nil {
		loc = time.Local
	}
	localNow := now.In(loc)
	candidate := time.Date(
		localNow.Year(), localNow.Month(), localNow.Day(),
		schedule.Hour, schedule.Minute, 0, 0, loc,
	)
	if !candidate.After(localNow) {
		candidate = candidate.AddDate(0, 0, 1)
	}
	return candidate, nil
}
