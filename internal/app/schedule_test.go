package app_test

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zhdsmy/ms365-e5-renew/internal/app"
)

func TestScheduleSettingsAndPersistence(t *testing.T) {
	cfg := makeEmptyTestConfig(t, "")
	cfg.Database = filepath.Join(t.TempDir(), "test.db")
	log := discardLogger()

	svc, err := app.New(cfg, app.Options{HTTPClient: http.DefaultClient, Logger: log})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	initial := svc.ScheduleSettings()
	base := app.DefaultSchedule
	base.Concurrency = cfg.Concurrency
	if initial.Schedule != base {
		t.Fatalf("initial schedule = %+v, want %+v", initial.Schedule, base)
	}
	if initial.Min != app.MinSchedule || initial.Max != app.MaxSchedule || initial.Defaults != app.DefaultSchedule {
		t.Fatalf("bounds = %+v/%+v, defaults = %+v", initial.Min, initial.Max, initial.Defaults)
	}

	if _, err := svc.UpdateSchedule(app.ScheduleUpdate{}); !isInputError(err, "no_changes") {
		t.Fatalf("empty update err = %v, want no_changes", err)
	}
	bad := []app.ScheduleUpdate{
		{IntervalMin: intPtr(59)},
		{IntervalMin: intPtr(86401)},
		{IntervalMax: intPtr(60)},
		{IntervalMax: intPtr(172801)},
		{ResumeAfter: intPtr(59)},
		{Concurrency: intPtr(0)},
		{Concurrency: intPtr(65)},
	}
	for _, u := range bad {
		if _, err := svc.UpdateSchedule(u); !isScheduleInvalid(err) {
			t.Fatalf("UpdateSchedule(%+v) err = %v, want invalid_schedule_*", u, err)
		}
	}
	// Cross-field: max must exceed min.
	if _, err := svc.UpdateSchedule(app.ScheduleUpdate{IntervalMin: intPtr(1200), IntervalMax: intPtr(1200)}); !isInputError(err, "invalid_schedule_interval_max") {
		t.Fatalf("equal intervals err = %v, want invalid_schedule_interval_max", err)
	}
	if got := svc.ScheduleSettings().Schedule; got != base {
		t.Fatalf("rejected updates changed schedule: %+v", got)
	}

	resp, err := svc.UpdateSchedule(app.ScheduleUpdate{
		IntervalMin: intPtr(600), IntervalMax: intPtr(900), ResumeAfter: intPtr(3600), Concurrency: intPtr(4),
	})
	if err != nil {
		t.Fatalf("UpdateSchedule: %v", err)
	}
	want := app.Schedule{IntervalMin: 600, IntervalMax: 900, ResumeAfter: 3600, Concurrency: 4}
	if resp.Schedule != want {
		t.Fatalf("updated schedule = %+v, want %+v", resp.Schedule, want)
	}
	if _, err := svc.UpdateSchedule(app.ScheduleUpdate{IntervalMax: intPtr(500)}); !isInputError(err, "invalid_schedule_interval_max") {
		t.Fatalf("lower max err = %v, want invalid_schedule_interval_max", err)
	}

	// Restart: saved schedule overrides config.yaml values.
	svc2, err := app.New(cfg, app.Options{HTTPClient: http.DefaultClient, Logger: log})
	if err != nil {
		t.Fatalf("restart New: %v", err)
	}
	if got := svc2.ScheduleSettings().Schedule; got != want {
		t.Fatalf("after restart = %+v, want %+v", got, want)
	}
	_ = svc2.Shutdown()
	_ = svc2.Close()
	_ = svc.Shutdown()
	_ = svc.Close()
}

func intPtr(v int) *int { return &v }

func isScheduleInvalid(err error) bool {
	var ie *app.InputError
	return errors.As(err, &ie) && strings.HasPrefix(ie.Code, "invalid_schedule_")
}

func isInputError(err error, code string) bool {
	var ie *app.InputError
	return errors.As(err, &ie) && ie.Code == code
}
