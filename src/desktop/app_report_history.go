package main

import (
	"fmt"
	"go-stock/backend/db"
	"go-stock/backend/models"
	"unicode/utf8"
)

func (a *App) GetDailyReviewByDate(date string) *models.DailyReview {
	var review models.DailyReview
	err := db.Dao.Where("review_date = ?", date).First(&review).Error
	if err != nil {
		return nil
	}
	review.DraftChars = utf8.RuneCountInString(review.Draft)
	return &review
}

func (a *App) GetDailyReviewList(page, pageSize int) *models.DailyReviewPageData {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 10
	}
	var total int64
	db.Dao.Model(&models.DailyReview{}).Count(&total)
	var list []models.DailyReview
	db.Dao.Order("review_date DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&list)
	for i := range list {
		list[i].DraftChars = utf8.RuneCountInString(list[i].Draft)
		// 列表不带全文：正文与草稿都不返回，只留字数（历史行据此显示「有草稿」）。
		list[i].Content = ""
		list[i].Draft = ""
		list[i].InputContext = ""
		list[i].DraftInputContext = ""
	}
	totalPages := 0
	if pageSize > 0 {
		totalPages = int((total + int64(pageSize) - 1) / int64(pageSize))
	}
	return &models.DailyReviewPageData{List: list, Total: total, Page: page, PageSize: pageSize, TotalPages: totalPages}
}

func (a *App) DeleteDailyReview(id uint) string {
	return deleteReview(targetForReview("daily"), id)
}

func (a *App) GetMorningStrategyByDate(date string) *models.MorningStrategy {
	var strategy models.MorningStrategy
	err := db.Dao.Where("strategy_date = ?", date).First(&strategy).Error
	if err != nil {
		return nil
	}
	strategy.DraftChars = utf8.RuneCountInString(strategy.Draft)
	return &strategy
}

func (a *App) GetMorningStrategyList(page, pageSize int) *models.MorningStrategyPageData {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 10
	}
	var total int64
	db.Dao.Model(&models.MorningStrategy{}).Count(&total)
	var list []models.MorningStrategy
	db.Dao.Order("strategy_date DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&list)
	for i := range list {
		list[i].DraftChars = utf8.RuneCountInString(list[i].Draft)
		// 列表不带全文：正文与草稿都不返回，只留字数（历史行据此显示「有草稿」）。
		list[i].Content = ""
		list[i].Draft = ""
		list[i].InputContext = ""
		list[i].DraftInputContext = ""
	}
	totalPages := 0
	if pageSize > 0 {
		totalPages = int((total + int64(pageSize) - 1) / int64(pageSize))
	}
	return &models.MorningStrategyPageData{List: list, Total: total, Page: page, PageSize: pageSize, TotalPages: totalPages}
}

func (a *App) DeleteMorningStrategy(id uint) string {
	return deleteReview(targetForReview("strategy"), id)
}

func deleteReview(target reviewTarget, id uint) string {
	result := db.Dao.Table(target.table).Where("id = ? AND COALESCE(status, '') <> ?", id, "generating").Delete(&struct{}{})
	if result.Error != nil {
		return fmt.Sprintf("删除失败：%v", result.Error)
	}
	if result.RowsAffected == 0 {
		return "删除失败：报告不存在或正在生成"
	}
	return "删除成功"
}
