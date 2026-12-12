package capability

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

// useBoardContextSample 把板块上下文的取数深口全换成样例，返回分时被调用的次数。
func useBoardContextSample(t *testing.T) *int {
	t.Helper()
	usePrevMetricCalendar(t)
	sample := boardSampleInputs(t)
	oldQ, oldT, oldD, oldM, oldP, oldA, oldN := boardCtxQuote, boardCtxTrend, boardCtxDaily, boardCtxMembers, boardCtxPool, boardCtxAnchors, boardCtxNow
	t.Cleanup(func() {
		boardCtxQuote, boardCtxTrend, boardCtxDaily, boardCtxMembers, boardCtxPool, boardCtxAnchors, boardCtxNow = oldQ, oldT, oldD, oldM, oldP, oldA, oldN
	})
	calls := 0
	boardCtxQuote = func(string) (market.BoardQuote, error) { return *sample.Quote, nil }
	boardCtxTrend = func(string) (*boardIntradayTrend, error) { calls++; return nil, nil }
	boardCtxDaily = func(string, int) ([]market.BoardDailyBar, error) { return sample.Daily, nil }
	boardCtxMembers = func(string) market.BKConstituentsFetch { return *sample.Members }
	boardCtxPool = func() market.PoolSnapshot { return *sample.Pool }
	boardCtxAnchors = func(string) ([]board.SectorAnchor, error) { return nil, nil }
	boardCtxNow = func() time.Time { return sample.Now }
	return &calls
}

func boardArchive(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "custom.db")
	archive, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = archive.Exec(`CREATE TABLE fund_flow_daily (board_type TEXT, code TEXT, name TEXT, trade_date TEXT, net_inflow INTEGER, last_snap_time TEXT, complete BOOLEAN);
 INSERT INTO fund_flow_daily VALUES ('industry','BK0477','sample','2026-11-13',123456,'2026-11-13 15:01:00',1);`)
	if err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// MCP/CLI 的 context 视图：调用方的 ctx 与库路径要一路传到板块上下文，且不取桌面分时。
func TestBoardMembersPassesContextAndHistoryOptions(t *testing.T) {
	calls := useBoardContextSample(t)
	path := boardArchive(t)
	p := BoardMembers(t.Context(), BoardMembersInput{Code: "bk0477", View: "context", HistoryDB: path})
	state, _ := p.Data.CurrentState.(map[string]any)
	if *calls != 0 || state["code"] != "BK0477" || state["kind"] != "industry" {
		t.Fatalf("context not routed with history db: calls=%d %+v", *calls, p)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	p = BoardMembers(ctx, BoardMembersInput{Code: "bk0477", View: "context", HistoryDB: path})
	if !strings.Contains(fmt.Sprint(p.Errors), "canceled") || p.Status == contract.StatusOK {
		t.Fatalf("caller cancellation lost: %+v", p)
	}
}

func TestCompactBoardContextKeepsCoverageAndTopMembers(t *testing.T) {
	board := BoardContext{Code: "BK0475", MemberStatus: "partial", MemberTotal: 24,
		Errors:  map[string]string{"members": "一页不可用"},
		Summary: BoardMemberSummary{Count: 18, Up: 12, Down: 3, Flat: 1, Follow: 8, LimitUp: 1, Broken: 2}}
	for i := 0; i < 18; i++ {
		pct := float64(i)
		board.Members = append(board.Members, BoardMember{Code: fmt.Sprintf("sh600%03d", i), ChangePct: &pct, LimitUp: i == 0})
	}
	out := compactBoardContext(board)
	members := out.State["top_members"].([]BoardMember)
	summary := out.State["summary"].(map[string]any)
	if len(members) != 15 || !members[0].LimitUp || members[1].Code != "sh600017" ||
		board.Members[1].Code != "sh600001" || *summary["up_ratio_pct"].(*float64) != 75 ||
		out.State["member_total"] != 24 || out.Errors["members"] == "" {
		t.Fatalf("compact context: %+v", out)
	}
}
