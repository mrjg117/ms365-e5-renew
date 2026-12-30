package app

import (
	"fmt"
	"time"
)

// Schedule holds the runtime scheduling settings. Durations are stored in
// seconds so they can be edited from the web UI and JSON API.
type Schedule struct {
	IntervalMin int `json:"interval_min"`
	IntervalMax int `json:"interval_max"`
	ResumeAfter int `json:"resume_after"`
	Concurrency int `json:"concurrency"`
}

// Schedule defaults and bounds. The web UI reads them from the API.
var (
	DefaultSchedule = Schedule{IntervalMin: 1000, IntervalMax: 2000, ResumeAfter: 86400, Concurrency: 8}
	MinSchedule     = Schedule{IntervalMin: 60, IntervalMax: 61, ResumeAfter: 60, Concurrency: 1}
	MaxSchedule     = Schedule{IntervalMin: 86400, IntervalMax: 172800, ResumeAfter: 604800, Concurrency: 64}
)

// ScheduleResponse is the payload of GET and PUT /api/schedule.
type ScheduleResponse struct {
	Schedule
	Defaults Schedule `json:"defaults"`
	Min      Schedule `json:"min"`
	Max      Schedule `json:"max"`
}

// ScheduleUpdate is the body of PUT /api/schedule. A missing or null field
// keeps the stored value.
type ScheduleUpdate struct {
	IntervalMin *int `json:"interval_min"`
	IntervalMax *int `json:"interval_max"`
	ResumeAfter *int `json:"resume_after"`
	Concurrency *int `json:"concurrency"`
}

func (s Schedule) validate() error {
	checks := []struct {
		field  string
		code   string
		label  string
		value  int
		minVal int
		maxVal int
	}{
		{"interval_min", "invalid_schedule_interval_min", "Minimum round interval", s.IntervalMin, MinSchedule.IntervalMin, MaxSchedule.IntervalMin},
		{"interval_max", "invalid_schedule_interval_max", "Maximum round interval", s.IntervalMax, MinSchedule.IntervalMax, MaxSchedule.IntervalMax},
		{"resume_after", "invalid_schedule_resume_after", "Auto-resume base delay", s.ResumeAfter, MinSchedule.ResumeAfter, MaxSchedule.ResumeAfter},
		{"concurrency", "invalid_schedule_concurrency", "Concurrency", s.Concurrency, MinSchedule.Concurrency, MaxSchedule.Concurrency},
	}
	for _, c := range checks {
		if c.value < c.minVal || c.value > c.maxVal {
			return &InputError{
				Code:    c.code,
				Message: fmt.Sprintf("%s must be between %d and %d seconds", c.label, c.minVal, c.maxVal),
				Params:  map[string]any{"min": c.minVal, "max": c.maxVal},
			}
		}
	}
	if s.IntervalMax <= s.IntervalMin {
		return &InputError{
			Code:    "invalid_schedule_interval_max",
			Message: "Maximum round interval must be greater than minimum round interval",
			Params:  map[string]any{"min": s.IntervalMin + 1, "max": MaxSchedule.IntervalMax},
		}
	}
	return nil
}

func scheduleFromConfig(intervalMin, intervalMax, resumeAfter time.Duration, concurrency int) Schedule {
	return Schedule{
		IntervalMin: int(intervalMin / time.Second),
		IntervalMax: int(intervalMax / time.Second),
		ResumeAfter: int(resumeAfter / time.Second),
		Concurrency: concurrency,
	}
}

func (s Schedule) interval() (time.Duration, time.Duration) {
	return time.Duration(s.IntervalMin) * time.Second, time.Duration(s.IntervalMax) * time.Second
}

func (s Schedule) resumeAfter() time.Duration {
	return time.Duration(s.ResumeAfter) * time.Second
}

// ScheduleSettings returns the payload of GET /api/schedule.
func (s *Service) ScheduleSettings() ScheduleResponse {
	s.mu.Lock()
	defer s.mu.Unlock()
	return scheduleResponse(scheduleFromConfig(s.cfg.IntervalMin, s.cfg.IntervalMax, s.cfg.ResumeAfter, s.cfg.Concurrency))
}

// UpdateSchedule validates and saves u. Changes apply to subsequent rounds;
// rounds already scheduled keep their next_run_at until they finish.
func (s *Service) UpdateSchedule(u ScheduleUpdate) (ScheduleResponse, error) {
	if u.IntervalMin == nil && u.IntervalMax == nil && u.ResumeAfter == nil && u.Concurrency == nil {
		return ScheduleResponse{}, &InputError{Code: "no_changes", Message: "No fields to update"}
	}

	s.saveMu.Lock()
	defer s.saveMu.Unlock()

	s.mu.Lock()
	next := scheduleFromConfig(s.cfg.IntervalMin, s.cfg.IntervalMax, s.cfg.ResumeAfter, s.cfg.Concurrency)
	s.mu.Unlock()
	if u.IntervalMin != nil {
		next.IntervalMin = *u.IntervalMin
	}
	if u.IntervalMax != nil {
		next.IntervalMax = *u.IntervalMax
	}
	if u.ResumeAfter != nil {
		next.ResumeAfter = *u.ResumeAfter
	}
	if u.Concurrency != nil {
		next.Concurrency = *u.Concurrency
	}
	if err := next.validate(); err != nil {
		return ScheduleResponse{}, err
	}
	if err := s.store.saveSchedule(next); err != nil {
		return ScheduleResponse{}, fmt.Errorf("save schedule: %w", err)
	}

	s.mu.Lock()
	s.cfg.IntervalMin, s.cfg.IntervalMax = next.interval()
	s.cfg.ResumeAfter = next.resumeAfter()
	s.cfg.Concurrency = next.Concurrency
	s.mu.Unlock()
	s.logger.Info("schedule changed", "interval_min", next.IntervalMin, "interval_max", next.IntervalMax,
		"resume_after", next.ResumeAfter, "concurrency", next.Concurrency)
	return scheduleResponse(next), nil
}

func scheduleResponse(s Schedule) ScheduleResponse {
	return ScheduleResponse{Schedule: s, Defaults: DefaultSchedule, Min: MinSchedule, Max: MaxSchedule}
}
