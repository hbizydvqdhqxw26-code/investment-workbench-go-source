package main

import (
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"go-stock/backend/data"
	"go-stock/backend/models"
)

// GetAiAssistantSession loads the saved messages for a session.
func (a *App) GetAiAssistantSession(sessionID string) (*models.AiAssistantSessionResp, error) {
	return data.GetAiAssistantSession(sessionID)
}

// SaveAiAssistantSession persists frontend messages independently of model execution.
func (a *App) SaveAiAssistantSession(sessionID string, messages []models.AiAssistantMessage) error {
	return data.SaveAiAssistantSession(sessionID, messages)
}

// ListAiAssistantSessions returns recent or matching saved sessions.
func (a *App) ListAiAssistantSessions(keyword string, limit int) []models.AiAssistantSessionMeta {
	sessions, err := data.ListAiAssistantSessions(keyword, limit)
	if err != nil {
		logger.SugaredLogger.Errorf("ListAiAssistantSessions failed: %v", err)
		return []models.AiAssistantSessionMeta{}
	}
	return sessions
}
