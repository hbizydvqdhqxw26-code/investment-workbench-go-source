package capability

import (
	"context"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"testing"
)

func TestReviewPoolDate(t *testing.T) {
	old := poolSnapshotFn
	defer func() { poolSnapshotFn = old }()
	poolSnapshotFn = func(context.Context, string) market.PoolSnapshot {
		return market.PoolSnapshot{Date: "20261202", Layer: resolve.LayerFrozen, Status: contract.StatusOK, ZT: []market.PoolStock{{Code: "sz000001"}}}
	}
	s := AnomalySource{}
	in := MarketReviewInput{Pool: "zt"}
	v, err := s.reviewCodes(t.Context(), in, "2026-12-02")
	if err != nil || len(v) != 1 || v[0] != "sz000001" {
		t.Fatal(v, err)
	}
	if _, err = s.reviewCodes(t.Context(), in, "2026-12-03"); err == nil {
		t.Fatal("stale pool")
	}
}

func TestReviewMatchedAndBreak(t *testing.T) {
	ctx := t.Context()
	db, closeDB, err := openReviewDB(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	_, err = db.ExecContext(ctx, `insert into sessions values ('2026-01-01',1),('2026-01-02',2),('2026-01-03',3);
 update clock set seq=3;
 insert into members(code,anchor,level) values ('a','2026-01-01',10),('b','2026-01-01',10),('c','2026-01-01',10);
 insert into quotes(seq,code,board,prev,c) values (1,'a','x',100,110),(1,'b','x',100,110),(1,'c','y',100,90),
 (1,'d','x',100,110),(1,'e','y',100,90),(1,'f','y',100,90),(1,'g','z',100,180);
 insert into quotes(seq,code,board,prev,c,base_changed) values(2,'a','x',10,9,1),(3,'a','x',9,12,0)`)
	if err != nil {
		t.Fatal(err)
	}
	q, err := reviewMatched(MarketReviewInput{Anchor: "2026-01-01", Control: "venue", Metric: "up", MinCell: 1})
	if err != nil {
		t.Fatal(err)
	}
	rows, _, err := reviewRead(ctx, db, q, 0)
	if err != nil {
		t.Fatal(err)
	}
	r := rows[0]
	if r["kept_outside"] != int64(3) || r["adjusted_diff"] != float64(0) || r["common_diff"] == r["raw_diff"] {
		t.Fatal(r)
	}
	rows, _, err = reviewRead(ctx, db, "select * from track where code='a' and t=0", 0)
	if err != nil || rows[0]["level"] != nil || rows[0]["transition"] != "uncomparable" {
		t.Fatal(rows, err)
	}
}

func TestReviewPeersExcludeCutoff(t *testing.T) {
	ctx := t.Context()
	db, closeDB, err := openReviewDB(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	_, err = db.ExecContext(ctx, `insert into sessions values ('1',1),('2',2),('3',3),('4',4);
 update clock set seq=4;
 with stocks(code,k) as (values('a',1),('b',2),('c',-1),('d',-2))
 insert into quotes(seq,code,name,board,prev,c)
 select seq,code,code,'x',100,100+k*seq from sessions cross join stocks`)
	if err != nil {
		t.Fatal(err)
	}
	p := ReviewPlan{Members: []ReviewMember{{Code: "a"}}}
	check := func() float64 {
		rows, _, _, err := reviewPeers(ctx, db, p, 1, 0)
		if err != nil || len(rows) != 1 || rows[0]["peers"].([]map[string]any)[0]["code"] != "b" {
			t.Fatal(rows, err)
		}
		return rows[0]["gap_pp"].(float64)
	}
	before := check()
	if _, err = db.ExecContext(ctx, "update quotes set c=10 where code='b' and seq=4"); err != nil {
		t.Fatal(err)
	}
	if check() <= before {
		t.Fatal("today must change gap only")
	}
}
