package product

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

// 采集任务：只能当时留下的资料由前台进程按各域发布节奏写入 archive.db。
// 每个域一行 collect_jobs，记录应采时点、实际覆盖、漏采、重试和下一次时间。
// 多个进程可同时运行 data collect：同一域靠租约代次保证一次只有一个写者，
// 迟到的结果仍按幂等写入数据表，但不能覆盖新租约的任务记录。

// JobState 采集任务状态。
type JobState string

const (
	JobNeverRun  JobState = "never_run"
	JobIdle      JobState = "idle"
	JobRunning   JobState = "running"
	JobFailed    JobState = "failed"
	JobCancelled JobState = "cancelled"
)

// CollectLease 单次采集的租约时长，也是单次采集的上限：超时的采集被取消，租约可被其他进程接管。
const CollectLease = 10 * time.Minute

// collectPoll 持续采集时最长的空等：用于发现其他进程的取消与恢复。
const collectPoll = time.Minute

const jobsDDL = `CREATE TABLE IF NOT EXISTS collect_jobs (
	domain TEXT PRIMARY KEY, state TEXT NOT NULL, cancel_requested INTEGER NOT NULL DEFAULT 0,
	lease_owner TEXT, lease_generation INTEGER NOT NULL DEFAULT 0, lease_expires_at TEXT,
	attempts INTEGER NOT NULL DEFAULT 0, last_started_at TEXT, last_finished_at TEXT, last_success_at TEXT,
	watermark TEXT, last_rows INTEGER, gaps TEXT, last_error TEXT, next_run_at TEXT, updated_at TEXT)`

// CollectOutcome 一次采集写入的结果。Watermark 是该域已连续覆盖到的日期或时点，空表示本次不推进。
type CollectOutcome struct {
	Rows      int      `json:"rows"`
	Watermark string   `json:"watermark,omitempty"`
	Gaps      []string `json:"gaps,omitempty"`
	Detail    any      `json:"detail,omitempty"`
}

// CollectDomain 一个采集域。Next 按上次结束时刻、覆盖水位与是否成功给出下一次应采时点。
type CollectDomain struct {
	Name string
	Next func(now time.Time, watermark string, ok bool) time.Time
	Run  func(ctx context.Context, db *sql.DB, now time.Time, watermark string) (CollectOutcome, error)
}

// Job 是 collect_jobs 的一行。
type Job struct {
	Domain          string   `json:"domain"`
	State           JobState `json:"state"`
	CancelRequested bool     `json:"cancel_requested"`
	LeaseOwner      string   `json:"lease_owner,omitempty"`
	LeaseGeneration int64    `json:"lease_generation"`
	LeaseExpiresAt  string   `json:"lease_expires_at,omitempty"`
	Attempts        int      `json:"attempts"`
	LastStartedAt   string   `json:"last_started_at,omitempty"`
	LastFinishedAt  string   `json:"last_finished_at,omitempty"`
	LastSuccessAt   string   `json:"last_success_at,omitempty"`
	Watermark       string   `json:"watermark,omitempty"`
	LastRows        int      `json:"last_rows"`
	Gaps            []string `json:"gaps"`
	LastError       string   `json:"last_error,omitempty"`
	NextRunAt       string   `json:"next_run_at,omitempty"`
	UpdatedAt       string   `json:"updated_at,omitempty"`
}

// CollectRun 一次采集尝试的记录；Skipped 非空表示本次没有运行。
type CollectRun struct {
	Domain          string          `json:"domain"`
	StartedAt       string          `json:"started_at"`
	FinishedAt      string          `json:"finished_at,omitempty"`
	LeaseGeneration int64           `json:"lease_generation,omitempty"`
	Outcome         *CollectOutcome `json:"outcome,omitempty"`
	Error           string          `json:"error,omitempty"`
	Skipped         string          `json:"skipped,omitempty"`
	LeaseLost       bool            `json:"lease_lost,omitempty"`
	NextRunAt       string          `json:"next_run_at,omitempty"`
}

// Collector 绑定一个可写归档与一组采集域。
type Collector struct {
	DB      *sql.DB
	Domains []CollectDomain
	Now     func() time.Time
	Owner   string
}

func stamp(t time.Time) string { return t.In(market.TradingLocation).Format(time.RFC3339) }

// CollectOwner 标识当前进程，写进租约便于诊断。
func CollectOwner() string {
	host, _ := os.Hostname()
	return fmt.Sprintf("%s/%d", host, os.Getpid())
}

// Domain 按名称返回采集域。
func (c Collector) Domain(name string) (CollectDomain, bool) {
	i := slices.IndexFunc(c.Domains, func(d CollectDomain) bool { return d.Name == name })
	if i < 0 {
		return CollectDomain{}, false
	}
	return c.Domains[i], true
}

// RunOnce 立即对每个域各采一次（已取消或被其他进程持有租约的域跳过）。
func (c Collector) RunOnce(ctx context.Context, domains []CollectDomain) ([]CollectRun, error) {
	runs := make([]CollectRun, 0, len(domains))
	for _, d := range domains {
		run, err := c.run(ctx, d)
		runs = append(runs, run)
		if err != nil {
			return runs, err
		}
	}
	return runs, nil
}

// Follow 前台持续采集：到期的域依次运行，每次运行交给 emit，直到 ctx 结束。
func (c Collector) Follow(ctx context.Context, domains []CollectDomain, emit func(CollectRun) error) error {
	for {
		wake := c.Now().Add(collectPoll)
		for _, d := range domains {
			job, err := c.job(ctx, d.Name)
			if err != nil {
				return err
			}
			if job.CancelRequested {
				continue
			}
			if due, ok := parseStamp(job.NextRunAt); ok && due.After(c.Now()) {
				if due.Before(wake) {
					wake = due
				}
				continue
			}
			run, err := c.run(ctx, d)
			if err != nil {
				return err
			}
			if err := emit(run); err != nil {
				return err
			}
			if due, ok := parseStamp(run.NextRunAt); ok && due.Before(wake) {
				wake = due
			}
		}
		timer := time.NewTimer(max(0, wake.Sub(c.Now())))
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func parseStamp(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, s)
	return t, err == nil && s != ""
}

// run 采一次；返回错误时一律写进 run.Error，调用方据此判失败（2026-12-08 实测：归档只读时
// 记录既无 Outcome 也无 Error，CLI 当成功去读 Outcome.Gaps，空指针崩溃）。
func (c Collector) run(ctx context.Context, d CollectDomain) (CollectRun, error) {
	run, err := c.runDomain(ctx, d)
	if err != nil && run.Error == "" {
		run.Error = err.Error()
	}
	return run, err
}

func (c Collector) runDomain(ctx context.Context, d CollectDomain) (CollectRun, error) {
	started := c.Now()
	run := CollectRun{Domain: d.Name, StartedAt: stamp(started)}
	if _, err := c.DB.ExecContext(ctx, `INSERT INTO collect_jobs (domain, state, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(domain) DO NOTHING`, d.Name, JobIdle, run.StartedAt); err != nil {
		return run, err
	}
	var generation int64
	var watermark string
	var attempts int
	err := c.DB.QueryRowContext(ctx, `UPDATE collect_jobs SET state = ?, lease_owner = ?, lease_generation = lease_generation + 1,
		lease_expires_at = ?, last_started_at = ?, updated_at = ?
		WHERE domain = ? AND cancel_requested = 0 AND (lease_owner IS NULL OR lease_expires_at <= ?)
		RETURNING lease_generation, COALESCE(watermark, ''), attempts`,
		JobRunning, c.Owner, stamp(started.Add(CollectLease)), run.StartedAt, run.StartedAt, d.Name, run.StartedAt).
		Scan(&generation, &watermark, &attempts)
	if errors.Is(err, sql.ErrNoRows) {
		job, err := c.job(ctx, d.Name)
		if err != nil {
			return run, err
		}
		run.NextRunAt = job.NextRunAt
		if job.CancelRequested {
			run.Skipped = "任务已取消，先运行 data jobs resume"
		} else {
			run.Skipped = fmt.Sprintf("%s 持有租约至 %s", job.LeaseOwner, job.LeaseExpiresAt)
		}
		return run, nil
	}
	if err != nil {
		return run, err
	}
	run.LeaseGeneration = generation

	runCtx, cancel := context.WithTimeout(ctx, CollectLease)
	outcome, runErr := d.Run(runCtx, c.DB, started, watermark)
	cancel()
	finished := c.Now()
	run.FinishedAt = stamp(finished)
	interrupted := ctx.Err() != nil
	ok := runErr == nil
	if ok {
		run.Outcome = &outcome
		if outcome.Watermark > watermark {
			watermark = outcome.Watermark
		}
		attempts = 0
	} else {
		run.Error = runErr.Error()
		if !interrupted {
			attempts++
		}
	}
	next := d.Next(finished, watermark, ok)
	state := JobIdle
	if interrupted {
		// 中断不算失败：下次 data collect 立即续采。
		next = finished
	} else if !ok {
		state = JobFailed
	}
	run.NextRunAt = stamp(next)
	gaps, _ := json.Marshal(outcome.Gaps)
	if outcome.Gaps == nil {
		gaps = []byte("[]")
	}
	var lastError any
	if !ok {
		lastError = run.Error
	}
	var success any
	if ok {
		success = run.FinishedAt
	}
	// 用不随调用方取消的上下文落任务记录，Ctrl-C 也要把租约交出去。
	res, err := c.DB.ExecContext(context.WithoutCancel(ctx), `UPDATE collect_jobs SET
		state = CASE WHEN cancel_requested = 1 THEN ? ELSE ? END,
		lease_owner = NULL, lease_expires_at = NULL, attempts = ?, last_finished_at = ?,
		last_success_at = COALESCE(?, last_success_at), watermark = NULLIF(?, ''),
		last_rows = CASE WHEN ? THEN ? ELSE last_rows END, gaps = CASE WHEN ? THEN ? ELSE gaps END,
		last_error = ?, next_run_at = ?, updated_at = ?
		WHERE domain = ? AND lease_generation = ?`,
		JobCancelled, state, attempts, run.FinishedAt, success, watermark,
		ok, outcome.Rows, ok, string(gaps), lastError, run.NextRunAt, run.FinishedAt, d.Name, generation)
	if err != nil {
		return run, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		run.LeaseLost = true
	}
	if interrupted {
		return run, ctx.Err()
	}
	return run, nil
}

func (c Collector) job(ctx context.Context, domain string) (Job, error) {
	job := Job{Domain: domain, State: JobNeverRun, Gaps: []string{}}
	var owner, expires, started, finished, success, watermark, gaps, lastErr, next, updated sql.NullString
	var rows sql.NullInt64
	err := c.DB.QueryRowContext(ctx, `SELECT state, cancel_requested, lease_owner, lease_generation, lease_expires_at, attempts,
		last_started_at, last_finished_at, last_success_at, watermark, last_rows, gaps, last_error, next_run_at, updated_at
		FROM collect_jobs WHERE domain = ?`, domain).Scan(&job.State, &job.CancelRequested, &owner, &job.LeaseGeneration,
		&expires, &job.Attempts, &started, &finished, &success, &watermark, &rows, &gaps, &lastErr, &next, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return job, nil
	}
	if err != nil {
		return job, err
	}
	job.LeaseOwner, job.LeaseExpiresAt, job.LastStartedAt = owner.String, expires.String, started.String
	job.LastFinishedAt, job.LastSuccessAt, job.Watermark = finished.String, success.String, watermark.String
	job.LastRows, job.LastError, job.NextRunAt, job.UpdatedAt = int(rows.Int64), lastErr.String, next.String, updated.String
	if gaps.String != "" {
		_ = json.Unmarshal([]byte(gaps.String), &job.Gaps)
	}
	// 进程被强杀后遗留的租约：过期即视为可续采，不当作仍在运行。
	if job.State == JobRunning && job.LeaseExpiresAt != "" && job.LeaseExpiresAt <= stamp(c.Now()) {
		job.State = JobFailed
		job.LastError = "上次采集未正常结束（租约已过期），下次运行会续采"
	}
	return job, nil
}

// Jobs 列出所有登记的域，未运行过的域也列出。
func (c Collector) Jobs(ctx context.Context) ([]Job, error) {
	jobs := make([]Job, 0, len(c.Domains))
	for _, d := range c.Domains {
		job, err := c.job(ctx, d.Name)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, nil
}

// Cancel 标记取消：正在运行的那一次照常落数据，之后不再运行，直到 Resume。
func (c Collector) Cancel(ctx context.Context, domain string) (Job, error) {
	now := stamp(c.Now())
	if _, err := c.DB.ExecContext(ctx, `INSERT INTO collect_jobs (domain, state, cancel_requested, updated_at) VALUES (?, ?, 1, ?)
		ON CONFLICT(domain) DO UPDATE SET cancel_requested = 1,
		state = CASE WHEN collect_jobs.state = ? AND collect_jobs.lease_expires_at > ? THEN collect_jobs.state ELSE excluded.state END,
		updated_at = excluded.updated_at`, domain, JobCancelled, now, JobRunning, now); err != nil {
		return Job{}, err
	}
	return c.job(ctx, domain)
}

// Resume 撤销取消并让该域在下一次 data collect 时立即运行；过期租约一并清除。
func (c Collector) Resume(ctx context.Context, domain string) (Job, error) {
	now := stamp(c.Now())
	if _, err := c.DB.ExecContext(ctx, `INSERT INTO collect_jobs (domain, state, next_run_at, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(domain) DO UPDATE SET cancel_requested = 0, next_run_at = excluded.next_run_at, updated_at = excluded.updated_at,
		state = CASE WHEN collect_jobs.state = ? AND collect_jobs.lease_expires_at > ? THEN collect_jobs.state ELSE excluded.state END,
		lease_owner = CASE WHEN collect_jobs.lease_expires_at > ? THEN collect_jobs.lease_owner END,
		lease_expires_at = CASE WHEN collect_jobs.lease_expires_at > ? THEN collect_jobs.lease_expires_at END`,
		domain, JobIdle, now, now, JobRunning, now, now, now); err != nil {
		return Job{}, err
	}
	return c.job(ctx, domain)
}
