package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"go-stock/backend/chat"
	"go-stock/backend/db"
	"go-stock/backend/models"

	"github.com/cloudwego/eino/adk"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type reviewTarget struct {
	table, dateColumn, eventPrefix string
}

func targetForReview(kind string) reviewTarget {
	if kind == "daily" {
		return reviewTarget{(models.DailyReview{}).TableName(), "review_date", "dailyReview"}
	}
	return reviewTarget{(models.MorningStrategy{}).TableName(), "strategy_date", "morningStrategy"}
}

func (target reviewTarget) row(conn *gorm.DB, date string) *gorm.DB {
	return conn.Table(target.table).Where(target.dateColumn+" = ?", date)
}

type reviewRun struct {
	mu     sync.Mutex
	cancel context.CancelFunc
	stop   adk.AgentCancelFunc
}

func (a *App) reviewParent() context.Context {
	if a.ctx == nil {
		return context.Background()
	}
	return a.ctx
}

func (a *App) ReadReviewContext(kind, date string) (capability.ReviewContext, error) {
	return capability.ReadReviewContext(a.reviewParent(), kind, date)
}

func (a *App) GenerateReview(kind, date string, aiConfigID int, expectedDigest string) (string, error) {
	a.reviewMu.Lock()
	if a.reviewClosing {
		a.reviewMu.Unlock()
		return "", errors.New("应用正在关闭，无法生成复盘")
	}
	a.reviewWG.Add(1)
	ctx, cancel := context.WithCancel(a.reviewParent())
	stopOption, stop := adk.WithCancel()
	run := &reviewRun{cancel: cancel, stop: stop}
	key := kind + "/" + date
	_, exists := a.reviewRuns.LoadOrStore(key, run)
	a.reviewMu.Unlock()
	if exists {
		cancel()
		a.reviewWG.Done()
		return "", errors.New("该日期正在生成报告")
	}
	started := false
	defer func() {
		if !started {
			cancel()
			a.reviewRuns.Delete(key)
			a.reviewWG.Done()
		}
	}()

	if err := capability.ValidateReviewRequest(kind, date); err != nil {
		return "", err
	}
	cfg, ok := sidebarConfigByID(aiConfigID)
	if !ok || cfg.ModelType == "embedding" {
		return "", errors.New("找不到所选对话连接")
	}
	connection := sidebarConnection(cfg)
	model, err := chat.PrepareFrozen(ctx, connection)
	if err != nil {
		return "", err
	}
	evidence, err := capability.ReadReviewContext(ctx, kind, date)
	if err != nil {
		return "", err
	}
	if expectedDigest != evidence.Digest {
		return "", errors.New("复盘数据已变化，请刷新后重新生成")
	}
	if evidence.AsOf == nil {
		return "", errors.New("所选日期无可用于生成的归档证据")
	}
	raw, err := json.Marshal(evidence)
	if err != nil {
		return "", err
	}
	conn := db.Dao
	target := targetForReview(kind)
	now := time.Now()
	fields := map[string]any{
		"status": "generating", "error_message": "", "draft": "", "draft_input_context": string(raw),
		"last_progress_at": nil, "updated_at": now,
	}
	fields[target.dateColumn] = date
	fields["created_at"] = now
	updates := []string{"status", "error_message", "draft", "draft_input_context", "last_progress_at", "updated_at"}
	if err := conn.WithContext(ctx).Table(target.table).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: target.dateColumn}}, DoUpdates: clause.AssignmentColumns(updates),
	}).Create(fields).Error; err != nil {
		return "", fmt.Errorf("创建报告失败：%w", err)
	}
	started = true
	go a.runReview(ctx, run, conn, target, key, evidence, string(raw), aiConfigID, connection.APIKey, model, stopOption)
	return "生成中", nil
}

func (a *App) stopReviewRuns(timeout time.Duration) bool {
	a.reviewMu.Lock()
	if !a.reviewClosing {
		a.reviewClosing = true
		drained := make(chan struct{})
		a.reviewDrained = drained
		go func() {
			a.reviewRuns.Range(func(_, value any) bool {
				run := value.(*reviewRun)
				run.cancel()
				run.stop(adk.WithAgentCancelMode(adk.CancelImmediate))
				return true
			})
			a.reviewWG.Wait()
			close(drained)
		}()
	}
	drained := a.reviewDrained
	a.reviewMu.Unlock()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-drained:
		return true
	case <-timer.C:
		return false
	}
}

func (a *App) CancelReview(kind, date string) {
	value, ok := a.reviewRuns.Load(kind + "/" + date)
	if !ok {
		return
	}
	run := value.(*reviewRun)
	run.mu.Lock()
	defer run.mu.Unlock()
	run.cancel()
	run.stop(adk.WithAgentCancelMode(adk.CancelImmediate))
}

func (a *App) runReview(ctx context.Context, run *reviewRun, conn *gorm.DB, target reviewTarget, key string, evidence capability.ReviewContext, raw string, aiConfigID int, apiKey string, model chat.FrozenRun, stopOption adk.AgentRunOption) {
	defer a.reviewWG.Done()
	defer run.cancel()
	started := time.Now()
	var body strings.Builder
	var persistErr error
	var lastSave time.Time
	task := "写一份盘后复盘。结合证据解释当天盘面，明确接下来值得验证的判断。"
	if evidence.Kind == "strategy" {
		task = "写一份盘前策略。结合前序证据说明开盘后值得关注的条件与风险。"
	}
	err := model(ctx, task, raw, stopOption, func(event chat.Event) {
		if event.Type != "delta" || ctx.Err() != nil {
			return
		}
		body.WriteString(event.Text)
		now := time.Now()
		if persistErr == nil && now.Sub(lastSave) >= time.Second {
			persistErr = target.row(conn, evidence.Date).Updates(map[string]any{"draft": body.String(), "last_progress_at": now}).Error
			lastSave = now
		}
		wailsEmit(a.ctx, target.eventPrefix+"Progress", map[string]string{"date": evidence.Date, "chunk": event.Text})
	})
	run.mu.Lock()
	defer run.mu.Unlock()
	if ctx.Err() != nil {
		err = errors.New("生成已取消")
	} else if err == nil {
		err = persistErr
	}
	content := strings.TrimSpace(body.String())
	if err == nil && content == "" {
		err = errors.New("模型未返回报告正文")
	}
	status, summary, message := "success", "", ""
	if err == nil {
		summary = reviewSummary(content)
		err = storeReviewSuccess(conn, target, evidence, raw, content, summary, aiConfigID, started)
	}
	if err != nil {
		status = "failed"
		message = err.Error()
		if apiKey != "" {
			message = strings.ReplaceAll(message, apiKey, "[已隐藏]")
		}
		fields := map[string]any{"status": status, "error_message": message, "draft": body.String(), "updated_at": time.Now()}
		if body.Len() > 0 {
			fields["last_progress_at"] = time.Now()
		}
		if saveErr := target.row(conn, evidence.Date).Updates(fields).Error; saveErr != nil {
			message += "。报告状态保存失败"
		}
	}
	// 先撤掉「生成中」再通知界面：界面收到完成事件后立刻重新生成，不能被旧标记拒绝。
	a.reviewRuns.Delete(key)
	wailsEmit(a.ctx, target.eventPrefix+"Generated", map[string]string{"date": evidence.Date, "status": status, "summary": summary, "errorMessage": message})
}

func reviewSummary(content string) string {
	line, _, _ := strings.Cut(content, "\n")
	line = strings.TrimSpace(strings.TrimLeft(line, "#"))
	chars := []rune(line)
	if len(chars) > 160 {
		return string(chars[:160])
	}
	return line
}

func storeReviewSuccess(conn *gorm.DB, target reviewTarget, evidence capability.ReviewContext, raw, content, summary string, aiConfigID int, started time.Time) error {
	return conn.Transaction(func(tx *gorm.DB) error {
		var previous models.ReportVersion
		if err := target.row(tx, evidence.Date).Select("version", "content", "summary", "input_as_of", "input_as_of_note", "input_digest", "input_context", "ai_config_id", "generated_at").Take(&previous).Error; err != nil {
			return err
		}
		version := 1
		if previous.Content == "" {
			var last int
			if err := tx.Model(&models.ReportVersion{}).Where("kind = ? AND report_date = ?", evidence.Kind, evidence.Date).
				Select("COALESCE(MAX(version), 0)").Scan(&last).Error; err != nil {
				return err
			}
			version = last + 1
		}
		if previous.Content != "" {
			previous.Kind, previous.ReportDate = evidence.Kind, evidence.Date
			previous.Version = max(previous.Version, 1)
			if err := tx.Create(&previous).Error; err != nil {
				return err
			}
			version = previous.Version + 1
		}
		now := time.Now()
		return target.row(tx, evidence.Date).Updates(map[string]any{
			"status": "success", "content": content, "summary": summary, "version": version,
			"input_as_of": evidence.AsOf, "input_as_of_note": "", "input_digest": evidence.Digest, "input_context": raw,
			"ai_config_id": aiConfigID, "trigger_type": "manual", "sys_prompt_id": 0,
			"generated_at": now, "duration_ms": now.Sub(started).Milliseconds(), "updated_at": now,
			"draft": "", "draft_input_context": "", "error_message": "",
		}).Error
	})
}

func migrateReviewReports(conn *gorm.DB) error {
	if err := conn.AutoMigrate(&models.DailyReview{}, &models.MorningStrategy{}, &models.ReportVersion{}); err != nil {
		return err
	}
	return conn.Transaction(func(tx *gorm.DB) error {
		for _, kind := range []string{"daily", "strategy"} {
			if err := tx.Table(targetForReview(kind).table).Where("status = ?", "generating").
				Updates(map[string]any{"status": "failed", "error_message": "应用重启，报告生成已中断"}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
