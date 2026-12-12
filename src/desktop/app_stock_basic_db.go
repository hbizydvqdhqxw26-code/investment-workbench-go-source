package main

// 全市场基础信息表（all_stock_info）的事务级安全刷新，以及 A/港/美基础表的通达信增量校准钩子。
//
// 观澜自主运行：不再拉取旧 go-stock fork HTTP 服务（stock_basic.json / stock_base_info_hk.json /
// stock_base_info_us.json）；A/港/美基础信息由本机通达信增量 upsert（tdxSyncAStock / tdxSyncHKUSStock）
// 承接，不清空老用户已有数据表。all_stock_info 仍保留「先取完整分页 → 50% 条数骤降守卫 → 单事务替换」语义。

import (
	"errors"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"go-stock/backend/db"
	"go-stock/backend/models"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

// 通达信增量校准钩子。方法表达式做成变量：测试换成记录器，
// 用例里就不会真的去连通达信、也不会在用例结束后还往已关闭的测试库写。
var (
	tdxSyncAStock    = (*App).syncStockBasicFromTdx
	tdxSyncHKUSStock = (*App).syncHKUSStockBasicFromTdx
)

// sourceMeta 一次取数的来源信息，跟着新数据一起交给替换逻辑：
// 条数骤降时要把「响应多大、源站自报什么码」写进日志，否则只剩一个行数没法判断是源站残缺还是市场真变了。
type sourceMeta struct {
	URL       string
	BodyBytes int
	Code      string // 响应体里的顶层 code（有就带；数组响应没有这个键，留空）
}

// minRowsForShrinkGuard 旧表够大才做条数骤降判断：小表（测试库、首次灌库）本来就会大幅变动。
const minRowsForShrinkGuard = 1000

// replaceStockTable 在一个事务里把整表换成新数据；插入失败整体回滚，旧数据不动。
// 替换前先挡「条数骤降」：旧行 ≥1000、新行数不足其一半 → 判为源站残缺，拒绝替换。
// 返回前的日志就是用户与排查者能看到的唯一记录：成功写行数变化，失败写表名与来源。
func replaceStockTable[T any](table string, source sourceMeta, rows []T) error {
	var zero T
	var before int64
	ownRows := func(tx *gorm.DB) *gorm.DB {
		// GORM 默认 AllowGlobalUpdate=false，没有 Where 的 Delete 会直接报「WHERE conditions required」。
		return tx.Unscoped().Model(&zero).Where("1=1")
	}
	err := db.Dao.Transaction(func(tx *gorm.DB) error {
		if err := ownRows(tx).Count(&before).Error; err != nil {
			return fmt.Errorf("统计旧行数失败：%w", err)
		}
		// 严格小于一半才拒绝：正好 50% 放行。
		if before >= minRowsForShrinkGuard && int64(len(rows))*2 < before {
			logger.SugaredLogger.Errorf(
				"拒绝替换 %s：旧 %d 行 → 新 %d 行（不足 50%%，疑似源站返回残缺数据）：来源=%s 响应=%d 字节 code=%q（表未改动）",
				table, before, len(rows), source.URL, source.BodyBytes, source.Code)
			return fmt.Errorf("新行数 %d 不足旧行数 %d 的 50%%：%s 响应 %d 字节 code=%q",
				len(rows), before, source.URL, source.BodyBytes, source.Code)
		}
		if err := ownRows(tx).Delete(&zero).Error; err != nil {
			return fmt.Errorf("清空旧数据失败：%w", err)
		}
		if err := tx.CreateInBatches(&rows, 400).Error; err != nil {
			return fmt.Errorf("写入新数据失败：%w", err)
		}
		return nil
	})
	if err != nil {
		logger.SugaredLogger.Errorf("替换 %s 失败（事务已回滚，旧数据保留）：来源=%s 原因=%s", table, source.URL, err)
		return err
	}
	logger.SugaredLogger.Infof("%s 基础信息已替换：%d 行 → %d 行（来源 %s）", table, before, len(rows), source.URL)
	return nil
}

// collectAllStocks 取完 1..2 页再返回：任何一页拿不到数据都算失败（半份数据不能顶替全量）。
// 只有「上一页不足一页」才收工——循环能走到下一页，说明上一页是满的，这时再空就是取数失败。
// 同时把各页响应的传输信息汇总成 sourceMeta（字节数相加、code 按页记），
// 这样条数骤降被拒绝时，日志里能写出真实响应大小，而不是 0 字节。
func collectAllStocks(pageSize int, fetch func(page int) *models.AllStocksResp) ([]models.AllStockInfo, sourceMeta, error) {
	var all []models.AllStockInfo
	meta := sourceMeta{}
	codes := make([]string, 0, 2)
	pages := 0
	for page := 1; page < 3; page++ {
		resp := fetch(page)
		if resp == nil {
			return nil, meta, fmt.Errorf("第 %d 页没有响应（不替换整表）", page)
		}
		pages++
		meta.BodyBytes += resp.BodyBytes
		if resp.HTTPStatus != 0 && (resp.HTTPStatus < 200 || resp.HTTPStatus >= 300) {
			return nil, meta, fmt.Errorf("第 %d 页 HTTP %d（不替换整表）", page, resp.HTTPStatus)
		}
		codes = append(codes, strconv.Itoa(resp.Code))
		items := resp.Result.Data
		if len(items) == 0 {
			return nil, meta, fmt.Errorf("第 %d 页没有数据（不替换整表）", page)
		}
		for _, item := range items {
			all = append(all, item.ToAllStockInfo())
		}
		if len(items) < pageSize {
			break
		}
	}
	if len(all) == 0 {
		return nil, meta, errors.New("没有取到任何股票（不替换整表）")
	}
	meta.URL = fmt.Sprintf("eastmoney xuangu 1..%d 页", pages)
	meta.Code = strings.Join(codes, "/")
	return all, meta, nil
}
