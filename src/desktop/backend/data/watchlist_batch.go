package data

import (
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"strings"
	"time"

	"go-stock/backend/db"

	"gorm.io/gorm"
)

// BatchWatchlistItem 批量加入自选/分组的单只输入（可带可选名称与参考价，避免同步阻塞拉行情）。
type BatchWatchlistItem struct {
	Code  string  `json:"code"`
	Name  string  `json:"name,omitempty"`
	Price float64 `json:"price,omitempty"`
}

// BatchWatchlistRequest 事务级批量加自选/分组请求。
// GroupID == 0 且 CreateGroupName == "" 时仅加入「全部自选」；
// CreateGroupName 非空时在同事务内先建组再写入，直接返回新建组 ID。
type BatchWatchlistRequest struct {
	Codes           []string             `json:"codes,omitempty"`
	Items           []BatchWatchlistItem `json:"items,omitempty"`
	GroupID         int                  `json:"groupId,omitempty"`
	CreateGroupName string               `json:"createGroupName,omitempty"`
}

// BatchWatchlistFailure 单只失败回执。
type BatchWatchlistFailure struct {
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// BatchWatchlistResult 事务级批量写入的精确回执（与撤销一一对应）。
type BatchWatchlistResult struct {
	Ok               bool                    `json:"ok"`
	GroupID          int                     `json:"groupId"`
	GroupName        string                  `json:"groupName,omitempty"`
	CreatedGroup     bool                    `json:"createdGroup,omitempty"`
	NewlyFollowed    []string                `json:"newlyFollowed"`
	AddedToGroupOnly []string                `json:"addedToGroupOnly"`
	AlreadyInGroup   []string                `json:"alreadyInGroup"`
	Failed           []BatchWatchlistFailure `json:"failed"`
	TotalInput       int                     `json:"totalInput"`
	Message          string                  `json:"message"`
}

// BatchWatchlistUndoRequest 精确撤销一次批量加入操作。
// 只移出本次新增的关注与分组关系，绝不误删原本已在自选或该分组里的股票。
type BatchWatchlistUndoRequest struct {
	GroupID          int      `json:"groupId"`
	CreatedGroup     bool     `json:"createdGroup,omitempty"`
	NewlyFollowed    []string `json:"newlyFollowed,omitempty"`
	AddedToGroupOnly []string `json:"addedToGroupOnly,omitempty"`
}

// BatchAddToWatchlistGroup 使用默认全局 DB 执行事务级批量加自选与加分组。
func BatchAddToWatchlistGroup(req BatchWatchlistRequest) BatchWatchlistResult {
	return BatchAddToWatchlistGroupWithDB(db.Dao, req)
}

// BatchUndoWatchlistAdd 使用默认全局 DB 精确撤销一次批量加入。
func BatchUndoWatchlistAdd(req BatchWatchlistUndoRequest) string {
	return BatchUndoWatchlistAddWithDB(db.Dao, req)
}

// BatchAddToWatchlistGroupWithDB 单事务批量写入自选与分组，与同步行情拉取解耦。
func BatchAddToWatchlistGroupWithDB(dao *gorm.DB, req BatchWatchlistRequest) BatchWatchlistResult {
	res := BatchWatchlistResult{
		NewlyFollowed:    []string{},
		AddedToGroupOnly: []string{},
		AlreadyInGroup:   []string{},
		Failed:           []BatchWatchlistFailure{},
	}
	if dao == nil {
		res.Message = "自选数据库未打开"
		return res
	}
	if err := db.MigrateWatchlistUnique(dao); err != nil {
		res.Message = fmt.Sprintf("自选唯一约束迁移失败：%v", err)
		return res
	}

	// 1. 合并去重输入（Items 优先，因为带名称/参考价提示）
	type cand struct {
		code  string
		name  string
		price float64
	}
	seen := make(map[string]struct{})
	cands := make([]cand, 0, len(req.Items)+len(req.Codes))
	push := func(rawCode, name string, price float64) {
		rawCode = strings.TrimSpace(rawCode)
		if rawCode == "" {
			return
		}
		res.TotalInput++
		norm := contract.NormalizeQuoteInput(rawCode)
		if norm == "" {
			res.Failed = append(res.Failed, BatchWatchlistFailure{Code: rawCode, Reason: "代码格式无法识别"})
			return
		}
		if _, dup := seen[norm]; dup {
			return
		}
		seen[norm] = struct{}{}
		cands = append(cands, cand{code: norm, name: strings.TrimSpace(name), price: price})
	}
	for _, it := range req.Items {
		push(it.Code, it.Name, it.Price)
	}
	for _, c := range req.Codes {
		push(c, "", 0)
	}
	if len(cands) == 0 && strings.TrimSpace(req.CreateGroupName) == "" {
		res.Message = "没有可加入的有效股票代码"
		return res
	}

	// 2. 尝试从本地基础表补齐缺失名称（纯本地 SQLite 查询，无网络阻塞）
	nameMap := make(map[string]string, len(cands))
	needNames := make([]string, 0)
	for _, c := range cands {
		if c.name != "" {
			nameMap[c.code] = c.name
		} else {
			needNames = append(needNames, c.code)
		}
	}
	if len(needNames) > 0 {
		lookupBatchNames(dao, needNames, nameMap)
	}

	// 3. 单事务完成建组 + 幂等写入 followed_stock + 幂等写入 group_stock_info
	err := dao.Transaction(func(tx *gorm.DB) error {
		targetGroupID := req.GroupID
		targetGroupName := ""

		createName := strings.TrimSpace(req.CreateGroupName)
		if createName != "" {
			var existing Group
			if err := tx.Where("name = ?", createName).First(&existing).Error; err == nil && existing.ID > 0 {
				targetGroupID = int(existing.ID)
				targetGroupName = existing.Name
			} else {
				var maxSort int
				tx.Model(&Group{}).Select("COALESCE(MAX(sort), 0)").Scan(&maxSort)
				g := Group{Name: createName, Sort: maxSort + 1}
				if err := tx.Create(&g).Error; err != nil {
					return fmt.Errorf("新建分组「%s」失败：%w", createName, err)
				}
				targetGroupID = int(g.ID)
				targetGroupName = g.Name
				res.CreatedGroup = true
			}
		} else if targetGroupID > 0 {
			var g Group
			if err := tx.Where("id = ?", targetGroupID).First(&g).Error; err != nil {
				return fmt.Errorf("目标分组不存在（ID=%d）", targetGroupID)
			}
			targetGroupName = g.Name
		}

		res.GroupID = targetGroupID
		res.GroupName = targetGroupName

		if len(cands) == 0 {
			return nil
		}

		allCodes := make([]string, len(cands))
		for i, c := range cands {
			allCodes[i] = c.code
		}

		// 查已有自选（含未删除和软删除）
		var activeFollowed []FollowedStock
		if err := tx.Model(&FollowedStock{}).Where("stock_code IN ? AND is_del = ?", allCodes, 0).Find(&activeFollowed).Error; err != nil {
			return fmt.Errorf("查询已有自选失败：%w", err)
		}
		followedSet := make(map[string]struct{}, len(activeFollowed))
		for _, f := range activeFollowed {
			followedSet[contract.NormalizeQuoteInput(f.StockCode)] = struct{}{}
		}

		// 查目标分组已有成员
		inGroupSet := make(map[string]struct{})
		if targetGroupID > 0 {
			var existingGroupRows []GroupStock
			if err := tx.Where("group_id = ? AND stock_code IN ?", targetGroupID, allCodes).Find(&existingGroupRows).Error; err != nil {
				return fmt.Errorf("查询分组成员失败：%w", err)
			}
			for _, gs := range existingGroupRows {
				inGroupSet[contract.NormalizeQuoteInput(gs.StockCode)] = struct{}{}
			}
		}

		var maxSort int64
		tx.Model(&FollowedStock{}).Select("COALESCE(MAX(sort), 0)").Scan(&maxSort)
		now := time.Now()

		for _, c := range cands {
			_, alreadyFollowed := followedSet[c.code]
			_, alreadyInGroup := inGroupSet[c.code]

			if !alreadyFollowed {
				maxSort++
				name := nameMap[c.code]
				if name == "" {
					name = c.code
				}
				// 检查是否存在软删除旧记录，若有则恢复，否则新建
				var softDeleted FollowedStock
				err := tx.Unscoped().Model(&FollowedStock{}).Where("stock_code = ?", c.code).First(&softDeleted).Error
				if err == nil && softDeleted.StockCode != "" {
					updates := map[string]any{
						"is_del": 0,
						"name":   name,
						"time":   now,
						"sort":   maxSort,
					}
					if c.price > 0 {
						updates["price"] = c.price
					}
					if err := tx.Unscoped().Model(&FollowedStock{}).Where("stock_code = ?", c.code).Updates(updates).Error; err != nil {
						res.Failed = append(res.Failed, BatchWatchlistFailure{Code: c.code, Reason: err.Error()})
						continue
					}
				} else {
					row := FollowedStock{
						StockCode:          c.code,
						Name:               name,
						Price:              c.price,
						Time:               now,
						Sort:               maxSort,
						AlarmChangePercent: 3,
					}
					if c.price > 0 {
						row.AlarmPrice = c.price + 1
					}
					if err := tx.Create(&row).Error; err != nil {
						res.Failed = append(res.Failed, BatchWatchlistFailure{Code: c.code, Reason: err.Error()})
						continue
					}
				}
				followedSet[c.code] = struct{}{}
				res.NewlyFollowed = append(res.NewlyFollowed, c.code)
			}

			if targetGroupID > 0 {
				if alreadyInGroup {
					res.AlreadyInGroup = append(res.AlreadyInGroup, c.code)
				} else {
					gs := GroupStock{GroupId: targetGroupID, StockCode: c.code}
					if err := tx.Create(&gs).Error; err != nil {
						res.Failed = append(res.Failed, BatchWatchlistFailure{Code: c.code, Reason: err.Error()})
						continue
					}
					inGroupSet[c.code] = struct{}{}
					if alreadyFollowed {
						res.AddedToGroupOnly = append(res.AddedToGroupOnly, c.code)
					}
				}
			} else if alreadyFollowed {
				res.AlreadyInGroup = append(res.AlreadyInGroup, c.code)
			}
		}

		return nil
	})
	if err != nil {
		res.Ok = false
		res.Message = err.Error()
		return res
	}

	res.Ok = true
	res.Message = formatBatchWatchlistMessage(res)
	return res
}

// BatchUndoWatchlistAddWithDB 精确撤销由 BatchAddToWatchlistGroup 产生的增量变更。
func BatchUndoWatchlistAddWithDB(dao *gorm.DB, req BatchWatchlistUndoRequest) string {
	if dao == nil {
		return "自选数据库未打开"
	}
	err := dao.Transaction(func(tx *gorm.DB) error {
		if req.GroupID > 0 {
			groupRemove := make([]string, 0, len(req.NewlyFollowed)+len(req.AddedToGroupOnly))
			for _, c := range req.NewlyFollowed {
				if exact := strings.TrimSpace(c); exact != "" {
					groupRemove = append(groupRemove, exact)
				}
			}
			for _, c := range req.AddedToGroupOnly {
				if exact := strings.TrimSpace(c); exact != "" {
					groupRemove = append(groupRemove, exact)
				}
			}
			if len(groupRemove) > 0 {
				if err := tx.Where("group_id = ? AND stock_code IN ?", req.GroupID, groupRemove).Delete(&GroupStock{}).Error; err != nil {
					return err
				}
			}
			if req.CreatedGroup {
				var remaining int64
				tx.Model(&GroupStock{}).Where("group_id = ?", req.GroupID).Count(&remaining)
				if remaining == 0 {
					if err := tx.Where("id = ?", req.GroupID).Delete(&Group{}).Error; err != nil {
						return err
					}
				}
			}
		}

		if len(req.NewlyFollowed) > 0 {
			unfollowCodes := make([]string, 0, len(req.NewlyFollowed))
			for _, c := range req.NewlyFollowed {
				if exact := strings.TrimSpace(c); exact != "" {
					unfollowCodes = append(unfollowCodes, exact)
				}
			}
			if len(unfollowCodes) > 0 {
				if err := tx.Model(&FollowedStock{}).Where("stock_code IN ?", unfollowCodes).Delete(&FollowedStock{}).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Sprintf("撤销失败：%v", err)
	}
	return "撤销成功"
}

func lookupBatchNames(dao *gorm.DB, codes []string, out map[string]string) {
	if dao == nil || len(codes) == 0 {
		return
	}
	// 同时构造 ts_code 候选（600519.SH / 000001.SZ / 920007.BJ）
	tsCodes := make([]string, 0, len(codes))
	for _, c := range codes {
		if len(c) == 8 && (strings.HasPrefix(c, "sh") || strings.HasPrefix(c, "sz") || strings.HasPrefix(c, "bj")) {
			tsCodes = append(tsCodes, c[2:]+"."+strings.ToUpper(c[:2]))
		}
	}
	if len(tsCodes) == 0 {
		return
	}
	var basics []StockBasic
	if err := dao.Select("ts_code, name").Where("ts_code IN ?", tsCodes).Find(&basics).Error; err == nil {
		for _, b := range basics {
			norm := contract.NormalizeQuoteInput(b.TsCode)
			if norm != "" && strings.TrimSpace(b.Name) != "" {
				out[norm] = strings.TrimSpace(b.Name)
			}
		}
	}
}

func formatBatchWatchlistMessage(res BatchWatchlistResult) string {
	addedTotal := len(res.NewlyFollowed) + len(res.AddedToGroupOnly)
	target := "自选"
	if res.GroupName != "" {
		target = "分组「" + res.GroupName + "」"
	}
	parts := make([]string, 0, 4)
	if res.CreatedGroup && res.GroupName != "" {
		parts = append(parts, fmt.Sprintf("已建%s", target))
	}
	if addedTotal > 0 {
		if len(res.NewlyFollowed) > 0 && len(res.AddedToGroupOnly) > 0 {
			parts = append(parts, fmt.Sprintf("加入 %d 只（新加自选 %d，已有自选归组 %d）", addedTotal, len(res.NewlyFollowed), len(res.AddedToGroupOnly)))
		} else if len(res.NewlyFollowed) > 0 {
			parts = append(parts, fmt.Sprintf("已加入%s %d 只", target, len(res.NewlyFollowed)))
		} else {
			parts = append(parts, fmt.Sprintf("已归入%s %d 只", target, len(res.AddedToGroupOnly)))
		}
	}
	if len(res.AlreadyInGroup) > 0 {
		parts = append(parts, fmt.Sprintf("%d 只已在组内（跳过）", len(res.AlreadyInGroup)))
	}
	if len(res.Failed) > 0 {
		parts = append(parts, fmt.Sprintf("%d 只失败", len(res.Failed)))
	}
	if len(parts) == 0 {
		return "无变更"
	}
	return strings.Join(parts, "，")
}
