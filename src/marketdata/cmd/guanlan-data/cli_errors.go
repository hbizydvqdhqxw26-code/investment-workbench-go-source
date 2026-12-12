package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	exitOK     = 0
	exitError  = 1
	exitUsage  = 2
	exitCancel = 130
)

// flagError 表示 CLI 语法、参数枚举、互斥或业务参数校验错误（退出码 2）。
type flagError struct {
	err error
}

func (e *flagError) Error() string { return e.err.Error() }
func (e *flagError) Unwrap() error { return e.err }

func flagErrorf(format string, args ...any) error {
	return &flagError{err: fmt.Errorf(format, args...)}
}

func wrapFlagError(err error) error {
	if err == nil {
		return nil
	}
	var fe *flagError
	if errors.As(err, &fe) {
		return err
	}
	return &flagError{err: err}
}

// codedError 携带精确退出码；silent 为 true 时表示主流程已输出诊断，main 不再重复打印。
type codedError struct {
	code   int
	err    error
	silent bool
}

func (e *codedError) Error() string {
	if e.err == nil {
		return ""
	}
	return e.err.Error()
}

func (e *codedError) Unwrap() error { return e.err }

func exitCodeFor(err error) int {
	if err == nil {
		return exitOK
	}
	if errors.Is(err, context.Canceled) {
		return exitCancel
	}
	var ce *codedError
	if errors.As(err, &ce) {
		return ce.code
	}
	var fe *flagError
	if errors.As(err, &fe) {
		return exitUsage
	}
	return exitError
}

func isSilentError(err error) bool {
	var ce *codedError
	return errors.As(err, &ce) && ce.silent
}

// packetExitStatus 从合法 C06 JSON 包识别语义退出码与单行诊断摘要。
// ok/empty/partial/stale -> 0；unavailable 按结构化错误键区分参数校验错 (2) 与运行期/源不可用 (1)。
func packetExitStatus(raw []byte) (int, string) {
	var env struct {
		Projection string            `json:"projection"`
		Status     string            `json:"status"`
		Errors     map[string]string `json:"errors"`
		Issues     []struct {
			Code   string `json:"code"`
			Detail string `json:"detail"`
		} `json:"issues"`
		Note *string `json:"note"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return exitError, "invalid C06 packet"
	}
	if env.Status != "unavailable" {
		return exitOK, ""
	}
	summary := firstPacketError(env.Projection, env.Errors, env.Note)
	for _, issue := range env.Issues {
		if strings.HasPrefix(issue.Code, "invalid_") || strings.HasPrefix(issue.Code, "missing_") || strings.HasPrefix(issue.Code, "conflict_") {
			return exitUsage, summary
		}
	}
	if len(env.Errors) > 0 {
		allValidation := true
		for k := range env.Errors {
			if !isValidationErrorKey(k) {
				allValidation = false
				break
			}
		}
		if allValidation {
			return exitUsage, summary
		}
	}
	return exitError, summary
}

func isValidationErrorKey(key string) bool {
	switch key {
	case "type", "code", "codes", "date", "dates", "period", "view", "selection",
		"days", "anchors", "timezone", "param", "params", "kind", "contract",
		"field", "sort", "limit", "cursor", "page", "query", "document_id", "spec", "expr":
		return true
	}
	return false
}

func firstPacketError(projection string, errs map[string]string, note *string) string {
	for k, v := range errs {
		if strings.TrimSpace(v) != "" {
			return fmt.Sprintf("%s unavailable (%s): %s", projection, k, v)
		}
	}
	if note != nil && strings.TrimSpace(*note) != "" {
		return fmt.Sprintf("%s unavailable: %s", projection, *note)
	}
	return fmt.Sprintf("%s unavailable", projection)
}
