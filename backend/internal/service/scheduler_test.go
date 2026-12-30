package service

import (
	"testing"
	"time"

	"recruitpulse/internal/model"
)

func TestNextRunSameDay(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 29, 8, 30, 0, 0, loc)
	next, err := NextRun(now, model.Schedule{Hour: 9, Minute: 15, Timezone: model.DefaultTimezone}, loc)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 29, 9, 15, 0, 0, loc)
	if !next.Equal(want) {
		t.Fatalf("NextRun = %v, want %v", next, want)
	}
}

func TestNextRunRollsToTomorrow(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 29, 9, 15, 0, 0, loc)
	next, err := NextRun(now, model.Schedule{Hour: 9, Minute: 15, Timezone: model.DefaultTimezone}, loc)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 30, 9, 15, 0, 0, loc)
	if !next.Equal(want) {
		t.Fatalf("NextRun = %v, want %v", next, want)
	}
}
