// Package scheduler runs Cadence's periodic background jobs and reports
// their status over HTTP.
//
// Only one process actually runs the jobs: Start takes a PostgreSQL
// advisory lock, so an embedded scheduler in cmd/api and a separately
// started cmd/worker never tick twice. The loser stays "standby" and
// simply reports status.
//
// Each job's interval (and optional time-of-day gate) lives in the
// job_config table and is re-read before every tick, so changing the
// schedule from the UI takes effect without a restart.
package scheduler

import (
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"cadence/internal/platform/httpserver"
	"cadence/internal/workspace"
	pkgerrors "cadence/pkg/errors"
)

// LockKey identifies the advisory lock that elects the job runner.
// (ASCII "STBT".)
const LockKey int64 = 0x53544254

// runTimeout bounds a single job execution, manual or scheduled.
const runTimeout = 2 * time.Minute

// Bounds for the configurable interval.
const (
	minInterval = 10 * time.Second
	maxInterval = 24 * time.Hour
)

// State is what this process is doing with the jobs.
type State string

const (
	// StateLeader runs the jobs.
	StateLeader State = "leader"
	// StateStandby found another process holding the lock.
	StateStandby State = "standby"
	// StateDisabled was started with Enabled=false (tests, API-only mode).
	StateDisabled State = "disabled"
)

// JobFunc performs one run and returns a short human-readable detail.
// cfg carries the schedule that triggered the run (interval, daily_at).
type JobFunc func(ctx context.Context, cfg Config) (detail string, err error)

// Job is one periodic task plus its last-run bookkeeping.
type Job struct {
	Name            string
	Description     string
	DefaultInterval time.Duration
	run             JobFunc

	mu         sync.Mutex
	running    bool
	lastRun    time.Time
	lastDur    time.Duration
	lastErr    string
	lastDetail string
	nextRun    time.Time
	interval   time.Duration
}

// Status is the wire representation of a job.
type Status struct {
	Name         string  `json:"name"`
	Description  string  `json:"description"`
	IntervalSecs int     `json:"interval_seconds"`
	DailyAt      *string `json:"daily_at"`
	Running      bool    `json:"running"`
	LastRunAt    *string `json:"last_run_at"`
	NextRunAt    *string `json:"next_run_at"`
	LastDuration int64   `json:"last_duration_ms"`
	LastError    *string `json:"last_error"`
	LastDetail   *string `json:"last_detail"`
}

// Scheduler owns the registered jobs and the election state.
type Scheduler struct {
	log   *slog.Logger
	store *Store
	jobs  []*Job
	// LeaderRetry is how often a standby re-checks the lock (default 30s).
	LeaderRetry time.Duration
	mu          sync.RWMutex
	state       State
	// conn holds the advisory lock for the process lifetime.
	conn *pgxpool.Conn
}

// New builds an empty scheduler. store may be nil (tests): schedules then
// come from the registered defaults and updates are rejected.
func New(log *slog.Logger, store *Store) *Scheduler {
	return &Scheduler{log: log, store: store, state: StateDisabled}
}

// Register adds a job. Call before Start.
func (s *Scheduler) Register(name, description string, interval time.Duration, fn JobFunc) {
	s.jobs = append(s.jobs, &Job{
		Name:            name,
		Description:     description,
		DefaultInterval: interval,
		run:             fn,
		interval:        interval,
	})
}

// Start elects the runner and launches one goroutine per job. When
// enabled is false (tests) it only records the disabled state.
func (s *Scheduler) Start(ctx context.Context, pool *pgxpool.Pool, enabled bool) {
	if len(s.jobs) == 0 {
		return
	}
	if !enabled {
		s.setState(StateDisabled)
		return
	}

	acquired, conn := tryLock(ctx, pool, s.log)
	if acquired {
		s.conn = conn
		s.setState(StateLeader)
		s.log.Info("scheduler leader", "jobs", len(s.jobs))
		s.startLoops(ctx)
		return
	}

	// Another process is running the jobs. Keep trying: if it dies, this
	// process must take over (a standby that never retries would leave the
	// deployment with no runner at all).
	s.setState(StateStandby)
	s.log.Info("scheduler standby: another process holds the lock",
		"retry_in", s.retryInterval())
	go s.awaitLeadership(ctx, pool)
}

// startLoops launches one goroutine per job (leader only).
func (s *Scheduler) startLoops(ctx context.Context) {
	for _, job := range s.jobs {
		go s.loop(ctx, job)
	}
}

// awaitLeadership polls for the advisory lock and takes over when the
// current leader goes away.
func (s *Scheduler) awaitLeadership(ctx context.Context, pool *pgxpool.Pool) {
	ticker := time.NewTicker(s.retryInterval())
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			acquired, conn := tryLock(ctx, pool, s.log)
			if !acquired {
				continue
			}
			s.conn = conn
			s.setState(StateLeader)
			s.log.Info("scheduler promoted to leader")
			s.startLoops(ctx)
			return
		}
	}
}

// retryInterval is how often a standby re-checks the lock.
func (s *Scheduler) retryInterval() time.Duration {
	s.mu.RLock()
	d := s.LeaderRetry
	s.mu.RUnlock()
	if d <= 0 {
		return 30 * time.Second
	}
	return d
}

// Stop releases the advisory lock (the pool conn is closed by its owner).
func (s *Scheduler) Stop(ctx context.Context) {
	if s.conn == nil {
		return
	}
	_, _ = s.conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", LockKey)
	s.conn.Release()
	s.conn = nil
}

// State reports the current election state.
func (s *Scheduler) State() State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state
}

// Statuses returns every job with its schedule and last-run information.
func (s *Scheduler) Statuses(ctx context.Context) []Status {
	s.mu.RLock()
	state := s.state
	s.mu.RUnlock()

	out := make([]Status, 0, len(s.jobs))
	for _, job := range s.jobs {
		cfg := s.configFor(ctx, job)
		job.mu.Lock()
		st := Status{
			Name:         job.Name,
			Description:  job.Description,
			IntervalSecs: int(cfg.Duration().Seconds()),
			Running:      job.running,
			LastDuration: job.lastDur.Milliseconds(),
		}
		if at := cfg.At(); at != "" {
			v := at
			st.DailyAt = &v
		}
		if !job.lastRun.IsZero() {
			v := job.lastRun.UTC().Format(time.RFC3339)
			st.LastRunAt = &v
		}
		if !job.nextRun.IsZero() && state == StateLeader {
			v := job.nextRun.UTC().Format(time.RFC3339)
			st.NextRunAt = &v
		}
		if job.lastErr != "" {
			v := job.lastErr
			st.LastError = &v
		}
		if job.lastDetail != "" {
			v := job.lastDetail
			st.LastDetail = &v
		}
		job.mu.Unlock()
		out = append(out, st)
	}
	return out
}

// RunNow executes one job immediately (idempotent jobs only, by design).
// The job sees Manual=true (and the caller's workspace), so it can do work
// the timer loop would skip — e.g. force a sync that already ran today.
func (s *Scheduler) RunNow(ctx context.Context, name string, wsID *uuid.UUID) (Status, error) {
	for _, job := range s.jobs {
		if job.Name != name {
			continue
		}
		cfg := s.configFor(ctx, job)
		cfg.Manual = true
		cfg.WorkspaceID = wsID
		s.execute(ctx, job, cfg)
		for _, st := range s.Statuses(ctx) {
			if st.Name == name {
				return st, nil
			}
		}
	}
	return Status{}, pkgerrors.ErrValidation.WithDetails(pkgerrors.Field("name", "unknown job"))
}

// Update validates and persists a new schedule for one job.
func (s *Scheduler) Update(ctx context.Context, name string, intervalSecs *int, dailyAt *string) (Status, error) {
	if s.store == nil {
		return Status{}, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("name", "schedules are not configurable in this mode"))
	}

	var job *Job
	for _, j := range s.jobs {
		if j.Name == name {
			job = j
			break
		}
	}
	if job == nil {
		return Status{}, pkgerrors.ErrValidation.WithDetails(pkgerrors.Field("name", "unknown job"))
	}

	cfg, err := s.store.Get(ctx, name, job.DefaultInterval)
	if err != nil {
		return Status{}, err
	}
	if intervalSecs != nil {
		d := time.Duration(*intervalSecs) * time.Second
		if d < minInterval || d > maxInterval {
			return Status{}, pkgerrors.ErrValidation.WithDetails(pkgerrors.Field(
				"interval_seconds", "must be between 10 and 86400"))
		}
		cfg.Interval = *intervalSecs
	}
	if dailyAt != nil {
		if *dailyAt == "" {
			cfg.DailyAt = nil
		} else if err := validateClock(*dailyAt); err != nil {
			return Status{}, err
		} else {
			cfg.DailyAt = dailyAt
		}
	}
	if err := s.store.Save(ctx, cfg); err != nil {
		return Status{}, err
	}
	for _, st := range s.Statuses(ctx) {
		if st.Name == name {
			return st, nil
		}
	}
	return Status{}, nil
}

var clockPattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

func validateClock(v string) error {
	if !clockPattern.MatchString(v) {
		return pkgerrors.ErrValidation.WithDetails(pkgerrors.Field("daily_at", "must be HH:MM (UTC)"))
	}
	return nil
}

// configFor reads the schedule, falling back to the registered default.
func (s *Scheduler) configFor(ctx context.Context, job *Job) Config {
	if s.store == nil {
		return Config{Name: job.Name, Interval: int(job.DefaultInterval.Seconds())}
	}
	cfg, err := s.store.Get(ctx, job.Name, job.DefaultInterval)
	if err != nil {
		s.log.Warn("could not load job config; using default", "job", job.Name, "err", err)
		return Config{Name: job.Name, Interval: int(job.DefaultInterval.Seconds())}
	}
	return cfg
}

func (s *Scheduler) loop(ctx context.Context, job *Job) {
	for {
		cfg := s.configFor(ctx, job)
		s.execute(ctx, job, cfg)

		timer := time.NewTimer(cfg.Duration())
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			// Re-read the schedule: the user may have changed it.
		}
	}
}

func (s *Scheduler) execute(ctx context.Context, job *Job, cfg Config) {
	job.mu.Lock()
	if job.running {
		job.mu.Unlock()
		return
	}
	job.running = true
	job.mu.Unlock()

	runCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), runTimeout)
	defer cancel()

	start := time.Now()
	detail, err := job.run(runCtx, cfg)
	elapsed := time.Since(start)

	job.mu.Lock()
	job.running = false
	job.lastRun = time.Now()
	job.lastDur = elapsed
	job.interval = cfg.Duration()
	job.nextRun = job.lastRun.Add(job.interval)
	if err != nil {
		job.lastErr = err.Error()
		s.log.Warn("scheduled job failed", "job", job.Name, "err", err, "elapsed", elapsed)
	} else {
		job.lastErr = ""
		if detail != "" {
			s.log.Info("scheduled job ran", "job", job.Name, "detail", detail, "elapsed", elapsed)
		}
	}
	job.lastDetail = detail
	job.mu.Unlock()
}

func (s *Scheduler) setState(state State) {
	s.mu.Lock()
	s.state = state
	s.mu.Unlock()
}

// tryLock attempts the advisory lock on a dedicated pooled connection.
func tryLock(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) (bool, *pgxpool.Conn) {
	if pool == nil {
		return false, nil
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		log.Warn("scheduler could not acquire a connection", "err", err)
		return false, nil
	}
	var ok bool
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", LockKey).Scan(&ok); err != nil {
		log.Warn("scheduler lock failed", "err", err)
		conn.Release()
		return false, nil
	}
	if !ok {
		conn.Release()
		return false, nil
	}
	return true, conn
}

// ---------- HTTP ----------

// Handler exposes the job list and schedule updates.
type Handler struct {
	sched *Scheduler
	log   *slog.Logger
}

// NewHandler builds the handler.
func NewHandler(sched *Scheduler, log *slog.Logger) *Handler {
	return &Handler{sched: sched, log: log}
}

// Routes mounts /jobs. Requires auth + workspace scope like every other
// business route.
func (h *Handler) Routes(r chi.Router) {
	r.Get("/jobs", h.list)
	r.Post("/jobs/{name}/run", h.runNow)
	r.Patch("/jobs/{name}", h.update)
}

type listResponse struct {
	State string   `json:"state"`
	Jobs  []Status `json:"jobs"`
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	if _, ok := workspace.FromContext(r.Context()); !ok {
		httpserver.RespondError(w, r, h.log, pkgerrors.ErrForbidden)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, listResponse{
		State: string(h.sched.State()),
		Jobs:  h.sched.Statuses(r.Context()),
	})
}

func (h *Handler) runNow(w http.ResponseWriter, r *http.Request) {
	auth, ok := workspace.FromContext(r.Context())
	if !ok {
		httpserver.RespondError(w, r, h.log, pkgerrors.ErrForbidden)
		return
	}
	wsID := auth.Workspace.ID
	status, err := h.sched.RunNow(r.Context(), chi.URLParam(r, "name"), &wsID)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]any{"job": status})
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	if _, ok := workspace.FromContext(r.Context()); !ok {
		httpserver.RespondError(w, r, h.log, pkgerrors.ErrForbidden)
		return
	}
	var req struct {
		IntervalSeconds *int    `json:"interval_seconds"`
		DailyAt         *string `json:"daily_at"`
	}
	if err := httpserver.DecodeJSON(w, r, &req); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	if req.IntervalSeconds == nil && req.DailyAt == nil {
		httpserver.RespondError(w, r, h.log, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("interval_seconds", "or daily_at is required")))
		return
	}
	status, err := h.sched.Update(r.Context(), chi.URLParam(r, "name"), req.IntervalSeconds, req.DailyAt)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]any{"job": status})
}
