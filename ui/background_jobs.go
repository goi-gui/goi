package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/goi-gui/goi/internal/platform"
)

// BackgroundJob is a persisted task definition and its latest state. Jobs are
// stored as JSON in the app data directory and can outlive the process: on
// Android the generated activity schedules a JobScheduler wake-up and the job
// resumes when the app process next starts; on desktop the app's own timer runs
// it while alive.
type BackgroundJob struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Payload     string    `json:"payload,omitempty"`
	NotBefore   time.Time `json:"notBefore"`
	MaxAttempts int       `json:"maxAttempts"`
	Attempts    int       `json:"attempts"`
	Status      string    `json:"status"` // queued, running, done, failed, canceled
	Result      string    `json:"result,omitempty"`
	Error       string    `json:"error,omitempty"`
	Updated     time.Time `json:"updated"`
}

// BackgroundJobHandler executes a job. The returned result is stored on the
// job; an error schedules a retry until MaxAttempts. ctx is canceled on app
// shutdown or timeout (the runner applies 5 minutes per attempt).
type BackgroundJobHandler func(ctx context.Context, job BackgroundJob) (string, error)

type backgroundJobStore struct {
	Jobs []BackgroundJob `json:"jobs"`
}

var (
	backgroundJobMu        sync.Mutex
	backgroundJobs         map[string]*BackgroundJob
	backgroundJobHandlers  = map[string]BackgroundJobHandler{}
	backgroundJobLoaded    bool
	backgroundJobStorePath string
	backgroundJobCallback  func(BackgroundJob)
	backgroundJobTimerMu   sync.Mutex
	backgroundJobTimers    = map[string]*time.Timer{}
	backgroundJobRunning   = map[string]bool{}
	backgroundJobSeq       uint64
	backgroundJobRecovered []BackgroundJob
	backgroundJobInitOnce  sync.Once
)

// SetBackgroundJobStorePath overrides the JSON file used for the persistent
// queue (tests and custom data roots). Passing "" restores DataDir().
func SetBackgroundJobStorePath(path string) {
	backgroundJobMu.Lock()
	backgroundJobStorePath = path
	backgroundJobLoaded = false
	backgroundJobs = nil
	backgroundJobMu.Unlock()
}

func backgroundJobsPathLocked() string {
	if backgroundJobStorePath != "" {
		return backgroundJobStorePath
	}
	dir := DataDir()
	if dir == "" {
		// A platform with no app data directory (a browser page) still runs the
		// queue in memory; only persistence is skipped.
		return ""
	}
	return filepath.Join(dir, "background_jobs.json")
}

func loadBackgroundJobsLocked() {
	if backgroundJobLoaded {
		return
	}
	backgroundJobLoaded = true
	if backgroundJobs == nil {
		backgroundJobs = map[string]*BackgroundJob{}
	}
	path := backgroundJobsPathLocked()
	if path == "" {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var store backgroundJobStore
	if err := json.Unmarshal(b, &store); err != nil {
		return
	}
	for i := range store.Jobs {
		j := store.Jobs[i]
		if j.ID == "" {
			continue
		}
		if j.Status == "running" {
			// Process died while running: report and resume it.
			j.Status = "queued"
			j.Attempts++
			if j.Attempts > j.MaxAttempts && j.MaxAttempts > 0 {
				j.Status = "failed"
				j.Error = "interrupted before completion"
			} else {
				backgroundJobRecovered = append(backgroundJobRecovered, j)
			}
			j.Updated = time.Now()
		}
		cp := j
		backgroundJobs[j.ID] = &cp
	}
}

func saveBackgroundJobsLocked() error {
	if backgroundJobs == nil {
		return nil
	}
	path := backgroundJobsPathLocked()
	if path == "" {
		return nil
	}
	store := backgroundJobStore{Jobs: make([]BackgroundJob, 0, len(backgroundJobs))}
	for _, j := range backgroundJobs {
		store.Jobs = append(store.Jobs, *j)
	}
	b, err := json.Marshal(store)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	err = os.WriteFile(tmp, b, 0o600)
	if err != nil && os.IsNotExist(err) {
		if mkErr := os.MkdirAll(filepath.Dir(path), 0o755); mkErr != nil {
			return mkErr
		}
		err = os.WriteFile(tmp, b, 0o600)
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// RegisterBackgroundJob registers the handler for a job name. Registering a
// nil handler removes it.
func RegisterBackgroundJob(name string, fn BackgroundJobHandler) {
	if name == "" {
		return
	}
	backgroundJobMu.Lock()
	if fn == nil {
		delete(backgroundJobHandlers, name)
	} else {
		backgroundJobHandlers[name] = fn
	}
	backgroundJobMu.Unlock()
}

// OnBackgroundJobResult installs a callback invoked after each job attempt
// finishes. It runs on the runner goroutine; use App.Post for UI updates.
func OnBackgroundJobResult(fn func(BackgroundJob)) {
	backgroundJobMu.Lock()
	backgroundJobCallback = fn
	backgroundJobMu.Unlock()
}

// ScheduleBackgroundJob adds a job to the persistent queue and wakes/arms its
// timer. Zero ID generates one; zero MaxAttempts means 3; zero NotBefore means
// now. Canceled/finished jobs with the same ID are replaced.
func ScheduleBackgroundJob(job BackgroundJob) (BackgroundJob, error) {
	if job.Name == "" {
		return BackgroundJob{}, errors.New("ui: background job needs a Name")
	}
	now := time.Now()
	if job.ID == "" {
		backgroundJobMu.Lock()
		backgroundJobSeq++
		job.ID = "job-" + strconv.FormatInt(now.UnixNano(), 36) + "-" + strconv.FormatUint(backgroundJobSeq, 36)
		backgroundJobMu.Unlock()
	}
	if job.MaxAttempts <= 0 {
		job.MaxAttempts = 3
	}
	if job.NotBefore.IsZero() {
		job.NotBefore = now
	}
	job.Status = "queued"
	job.Attempts = 0
	job.Result, job.Error = "", ""
	job.Updated = now
	backgroundJobMu.Lock()
	loadBackgroundJobsLocked()
	cp := job
	backgroundJobs[job.ID] = &cp
	err := saveBackgroundJobsLocked()
	backgroundJobMu.Unlock()
	if err != nil {
		return BackgroundJob{}, err
	}
	platform.QueueBackgroundJobRequest("schedule", job.ID, job.NotBefore)
	armBackgroundJobTimer(cp)
	// Kick the runner for already-due jobs.
	pumpBackgroundJobs()
	return job, nil
}

// CancelBackgroundJob marks a queued job canceled and disarms its timer. It
// returns an error only when the job does not exist.
func CancelBackgroundJob(id string) error {
	backgroundJobMu.Lock()
	loadBackgroundJobsLocked()
	j, ok := backgroundJobs[id]
	if !ok {
		backgroundJobMu.Unlock()
		return fmt.Errorf("ui: no background job %q", id)
	}
	j.Status = "canceled"
	j.Updated = time.Now()
	err := saveBackgroundJobsLocked()
	backgroundJobMu.Unlock()
	backgroundJobTimerMu.Lock()
	if t := backgroundJobTimers[id]; t != nil {
		t.Stop()
		delete(backgroundJobTimers, id)
	}
	backgroundJobTimerMu.Unlock()
	platform.QueueBackgroundJobRequest("cancel", id, time.Now())
	return err
}

// BackgroundJobs returns snapshots of every persisted job.
func BackgroundJobs() []BackgroundJob {
	backgroundJobMu.Lock()
	defer backgroundJobMu.Unlock()
	loadBackgroundJobsLocked()
	out := make([]BackgroundJob, 0, len(backgroundJobs))
	for _, j := range backgroundJobs {
		out = append(out, *j)
	}
	return out
}

// BackgroundJobByID returns one job snapshot.
func BackgroundJobByID(id string) (BackgroundJob, bool) {
	backgroundJobMu.Lock()
	defer backgroundJobMu.Unlock()
	loadBackgroundJobsLocked()
	j, ok := backgroundJobs[id]
	if !ok {
		return BackgroundJob{}, false
	}
	return *j, true
}

// RecoveredBackgroundJobs returns jobs that were interrupted by a process
// death and queued for resume when the store was loaded; the list is cleared
// by this call so the app can report them once.
func RecoveredBackgroundJobs() []BackgroundJob {
	backgroundJobMu.Lock()
	defer backgroundJobMu.Unlock()
	loadBackgroundJobsLocked()
	out := append([]BackgroundJob(nil), backgroundJobRecovered...)
	backgroundJobRecovered = nil
	return out
}

// ResumeBackgroundJobs reloads and starts due jobs; the app frame loop calls
// this automatically on startup. Apps may call it from an event or after
// RegisterBackgroundJob to run a queued job immediately.
func ResumeBackgroundJobs() { pumpBackgroundJobs() }

func armBackgroundJobTimer(job BackgroundJob) {
	delay := time.Until(job.NotBefore)
	if delay < 0 {
		delay = 0
	}
	backgroundJobTimerMu.Lock()
	if old := backgroundJobTimers[job.ID]; old != nil {
		old.Stop()
	}
	var t *time.Timer
	t = time.AfterFunc(delay, func() {
		backgroundJobTimerMu.Lock()
		if backgroundJobTimers[job.ID] == t {
			delete(backgroundJobTimers, job.ID)
		}
		backgroundJobTimerMu.Unlock()
		pumpBackgroundJobs()
	})
	backgroundJobTimers[job.ID] = t
	backgroundJobTimerMu.Unlock()
}

func pumpBackgroundJobs() {
	now := time.Now()
	var due []BackgroundJob
	backgroundJobMu.Lock()
	loadBackgroundJobsLocked()
	for _, j := range backgroundJobs {
		if j.Status != "queued" || j.NotBefore.After(now) {
			continue
		}
		if j.Attempts >= j.MaxAttempts && j.MaxAttempts > 0 {
			j.Status = "failed"
			j.Error = "maximum attempts reached"
			j.Updated = now
			continue
		}
		if backgroundJobRunning[j.ID] {
			continue
		}
		if _, ok := backgroundJobHandlers[j.Name]; !ok {
			continue
		}
		backgroundJobRunning[j.ID] = true
		j.Status = "running"
		j.Attempts++
		j.Updated = now
		due = append(due, *j)
	}
	if len(due) > 0 {
		_ = saveBackgroundJobsLocked()
	}
	backgroundJobMu.Unlock()
	for _, job := range due {
		go runBackgroundJob(job)
	}
}

func runBackgroundJob(job BackgroundJob) {
	defer func() {
		backgroundJobMu.Lock()
		delete(backgroundJobRunning, job.ID)
		backgroundJobMu.Unlock()
	}()
	backgroundJobMu.Lock()
	handler := backgroundJobHandlers[job.Name]
	backgroundJobMu.Unlock()
	var result string
	var err error
	if handler == nil {
		err = fmt.Errorf("no handler registered for job %q", job.Name)
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		func() {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("background job panic: %v", r)
				}
			}()
			result, err = handler(ctx, job)
		}()
		cancel()
	}
	now := time.Now()
	var next time.Time
	backgroundJobMu.Lock()
	if cur, ok := backgroundJobs[job.ID]; ok && cur.Status == "running" {
		cur.Updated = now
		if err == nil {
			cur.Status = "done"
			cur.Result = result
			cur.Error = ""
		} else if cur.Attempts >= cur.MaxAttempts {
			cur.Status = "failed"
			cur.Error = err.Error()
		} else {
			cur.Status = "queued"
			cur.Error = err.Error()
			// Exponential backoff: 2s, 4s, 8s ... capped at 1 minute.
			delay := time.Duration(1<<min(cur.Attempts, 6)) * time.Second
			if delay > time.Minute {
				delay = time.Minute
			}
			cur.NotBefore = now.Add(delay)
			next = cur.NotBefore
		}
		job = *cur
	}
	saveErr := saveBackgroundJobsLocked()
	cb := backgroundJobCallback
	backgroundJobMu.Unlock()
	if !next.IsZero() {
		platform.QueueBackgroundJobRequest("schedule", job.ID, next)
		armBackgroundJobTimer(job)
	}
	_ = saveErr
	if cb != nil {
		cb(job)
	}
}

func initBackgroundJobPump() {
	backgroundJobInitOnce.Do(func() {
		backgroundJobMu.Lock()
		loadBackgroundJobsLocked()
		var queued []BackgroundJob
		for _, j := range backgroundJobs {
			if j.Status == "queued" {
				queued = append(queued, *j)
			}
		}
		backgroundJobMu.Unlock()
		for _, j := range queued {
			armBackgroundJobTimer(j)
		}
		go pumpBackgroundJobs()
	})
}
