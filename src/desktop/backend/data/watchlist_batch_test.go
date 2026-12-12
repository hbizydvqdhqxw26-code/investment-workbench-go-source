package data

import (
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	_ "modernc.org/sqlite"
)

func openTestWatchlistDB(t *testing.T) *gorm.DB {
	t.Helper()
	dao, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: ":memory:"}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open memory sqlite: %v", err)
	}
	if err := dao.AutoMigrate(&FollowedStock{}, &Group{}, &GroupStock{}, &StockBasic{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return dao
}

func TestBatchAddToWatchlistGroup_TransactionalIdempotentAndUndo(t *testing.T) {
	dao := openTestWatchlistDB(t)
	dao.Create(&StockBasic{TsCode: "600519.SH", Name: "贵州茅台"})
	dao.Create(&StockBasic{TsCode: "300750.SZ", Name: "宁德时代"})
	// 预先关注 600519，模拟已有自选
	dao.Create(&FollowedStock{StockCode: "sh600519", Name: "贵州茅台", Sort: 1})

	// 1. 一次事务内新建分组 + 批量加入（含已关注、未关注、重复代码）
	res := BatchAddToWatchlistGroupWithDB(dao, BatchWatchlistRequest{
		CreateGroupName: "龙头观察",
		Items: []BatchWatchlistItem{
			{Code: "600519"},
			{Code: "sz300750", Name: "宁德时代", Price: 250.5},
			{Code: "300750.SZ"}, // 重复应去重
		},
	})
	if !res.Ok {
		t.Fatalf("expected ok, got err: %s", res.Message)
	}
	if !res.CreatedGroup || res.GroupID == 0 || res.GroupName != "龙头观察" {
		t.Fatalf("unexpected group result: %+v", res)
	}
	if len(res.NewlyFollowed) != 1 || res.NewlyFollowed[0] != "sz300750" {
		t.Fatalf("expected newlyFollowed=[sz300750], got %+v", res.NewlyFollowed)
	}
	if len(res.AddedToGroupOnly) != 1 || res.AddedToGroupOnly[0] != "sh600519" {
		t.Fatalf("expected addedToGroupOnly=[sh600519], got %+v", res.AddedToGroupOnly)
	}
	if len(res.AlreadyInGroup) != 0 {
		t.Fatalf("expected empty alreadyInGroup, got %+v", res.AlreadyInGroup)
	}

	// 2. 再次提交同一批应完全幂等跳过
	res2 := BatchAddToWatchlistGroupWithDB(dao, BatchWatchlistRequest{
		GroupID: res.GroupID,
		Codes:   []string{"sh600519", "sz300750"},
	})
	if !res2.Ok || len(res2.NewlyFollowed) != 0 || len(res2.AddedToGroupOnly) != 0 || len(res2.AlreadyInGroup) != 2 {
		t.Fatalf("expected idempotent skip, got %+v", res2)
	}

	// 3. 精确撤销第一批：应删掉 sz300750 的自选与新建组，但保留 sh600519 原有自选！
	undoMsg := BatchUndoWatchlistAddWithDB(dao, BatchWatchlistUndoRequest{
		GroupID:          res.GroupID,
		CreatedGroup:     res.CreatedGroup,
		NewlyFollowed:    res.NewlyFollowed,
		AddedToGroupOnly: res.AddedToGroupOnly,
	})
	if undoMsg != "撤销成功" {
		t.Fatalf("expected undo ok, got %q", undoMsg)
	}

	var followed []FollowedStock
	dao.Where("is_del = 0").Find(&followed)
	if len(followed) != 1 || followed[0].StockCode != "sh600519" {
		t.Fatalf("undo should preserve pre-existing sh600519 only, got %+v", followed)
	}
	var groups []Group
	dao.Find(&groups)
	if len(groups) != 0 {
		t.Fatalf("undo should delete empty newly created group, got %+v", groups)
	}
}

func TestUnFollowAndRemoveStockGroup_ExactKeyCoexistingAliases(t *testing.T) {
	dao := openTestWatchlistDB(t)
	grp := Group{Name: "测试分组", Sort: 1}
	if err := dao.Create(&grp).Error; err != nil {
		t.Fatalf("create group: %v", err)
	}
	for _, row := range []FollowedStock{
		{StockCode: "hk700", Name: "腾讯旧键", AlarmPrice: 310, Sort: 1},
		{StockCode: "hk00700", Name: "腾讯新键", AlarmPrice: 420, Sort: 2},
		{StockCode: "sh600519", Name: "贵州茅台", AlarmPrice: 1800, Sort: 3},
		{StockCode: "usAAPL", Name: "苹果", AlarmPrice: 230, Sort: 4},
	} {
		if err := dao.Create(&row).Error; err != nil {
			t.Fatalf("seed followed %s: %v", row.StockCode, err)
		}
	}
	for _, code := range []string{"hk700", "hk00700"} {
		if err := dao.Create(&GroupStock{GroupId: int(grp.ID), StockCode: code}).Error; err != nil {
			t.Fatalf("seed group stock %s: %v", code, err)
		}
	}

	if got := unfollowStockWithDB(dao, "hk700"); got != "取消关注成功" {
		t.Fatalf("unfollow hk700 = %q, want 取消关注成功", got)
	}
	var kept FollowedStock
	if err := dao.Where("stock_code = ?", "hk00700").First(&kept).Error; err != nil {
		t.Fatalf("hk00700 should remain active: %v", err)
	}
	if kept.AlarmPrice != 420 {
		t.Fatalf("hk00700 alarmPrice = %v, want 420", kept.AlarmPrice)
	}
	var gone FollowedStock
	if err := dao.Where("stock_code = ?", "hk700").First(&gone).Error; err == nil {
		t.Fatalf("hk700 should be soft-deleted, still active: %+v", gone)
	}

	// Repeating delete on soft-deleted legacy hk700 must NOT fall back to hk00700.
	if got := unfollowStockWithDB(dao, "hk700"); got == "取消关注成功" {
		t.Fatalf("repeating delete of soft-deleted hk700 unexpectedly succeeded: %q", got)
	}
	if err := dao.Where("stock_code = ?", "hk00700").First(&kept).Error; err != nil || kept.AlarmPrice != 420 {
		t.Fatalf("hk00700 must stay intact after repeat delete: %v %+v", err, kept)
	}

	if got := unfollowStockWithDB(dao, "sz000001"); got != "取消关注失败：未找到对应自选记录" {
		t.Fatalf("unfollow absent code = %q, want not-found error", got)
	}
	if got := unfollowStockWithDB(dao, "600519"); got != "取消关注成功" {
		t.Fatalf("unfollow fallback 600519 -> sh600519 = %q, want 取消关注成功", got)
	}
	if got := unfollowStockWithDB(dao, "gb_aapl"); got != "取消关注成功" {
		t.Fatalf("unfollow legacy gb_aapl -> usAAPL = %q, want 取消关注成功", got)
	}

	gapi := NewStockGroupApi(dao)
	if !gapi.RemoveStockGroup("hk700", "", int(grp.ID)) {
		t.Fatal("RemoveStockGroup hk700 should succeed")
	}
	var gMembers []GroupStock
	dao.Where("group_id = ?", grp.ID).Find(&gMembers)
	if len(gMembers) != 1 || gMembers[0].StockCode != "hk00700" {
		t.Fatalf("group members after removing hk700 = %+v, want only hk00700", gMembers)
	}
	if gapi.RemoveStockGroup("hk700", "", int(grp.ID)) {
		t.Fatal("repeating RemoveStockGroup hk700 should return false and preserve hk00700")
	}
	dao.Where("group_id = ?", grp.ID).Find(&gMembers)
	if len(gMembers) != 1 || gMembers[0].StockCode != "hk00700" {
		t.Fatalf("hk00700 lost after repeat RemoveStockGroup: %+v", gMembers)
	}
	if gapi.RemoveStockGroup("sz000001", "", int(grp.ID)) {
		t.Fatal("RemoveStockGroup absent code should return false")
	}
}

func TestBatchUndoWatchlistAdd_ExactReceiptPreservesCoexistingAlias(t *testing.T) {
	dao := openTestWatchlistDB(t)
	grp := Group{Name: "港股组", Sort: 1}
	if err := dao.Create(&grp).Error; err != nil {
		t.Fatalf("create group: %v", err)
	}
	for _, row := range []FollowedStock{
		{StockCode: "hk700", Name: "腾讯旧键", AlarmPrice: 310, Sort: 1},
		{StockCode: "hk00700", Name: "腾讯新键", AlarmPrice: 420, Sort: 2},
	} {
		dao.Create(&row)
		dao.Create(&GroupStock{GroupId: int(grp.ID), StockCode: row.StockCode})
	}

	msg := BatchUndoWatchlistAddWithDB(dao, BatchWatchlistUndoRequest{
		GroupID:       int(grp.ID),
		NewlyFollowed: []string{"hk700"},
	})
	if msg != "撤销成功" {
		t.Fatalf("BatchUndoWatchlistAddWithDB = %q, want 撤销成功", msg)
	}
	var followed []FollowedStock
	dao.Where("is_del = 0").Find(&followed)
	if len(followed) != 1 || followed[0].StockCode != "hk00700" || followed[0].AlarmPrice != 420 {
		t.Fatalf("undo should keep hk00700 untouched, got %+v", followed)
	}
	var gMembers []GroupStock
	dao.Where("group_id = ?", grp.ID).Find(&gMembers)
	if len(gMembers) != 1 || gMembers[0].StockCode != "hk00700" {
		t.Fatalf("group undo should keep hk00700 untouched, got %+v", gMembers)
	}

	// Repeating batch undo must remain a no-op for coexisting hk00700.
	if msg := BatchUndoWatchlistAddWithDB(dao, BatchWatchlistUndoRequest{
		GroupID:       int(grp.ID),
		NewlyFollowed: []string{"hk700"},
	}); msg != "撤销成功" {
		t.Fatalf("repeat undo = %q", msg)
	}
	dao.Where("is_del = 0").Find(&followed)
	if len(followed) != 1 || followed[0].StockCode != "hk00700" {
		t.Fatalf("repeat undo mutated coexisting hk00700: %+v", followed)
	}
}
