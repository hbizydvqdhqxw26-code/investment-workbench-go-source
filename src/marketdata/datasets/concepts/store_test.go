package concepts

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/internal/testsupport"

	"gorm.io/gorm"
)

func newConceptTestStore(t *testing.T) (*SQLiteStore, *gorm.DB) {
	t.Helper()
	dao := testsupport.TempDB(t)
	return NewSQLiteStore(func() *gorm.DB { return dao }), dao
}

func testMembership(secCode, boardCode, boardName string, rank int) Membership {
	return Membership{SecCode: secCode, BoardCode: boardCode, BoardName: boardName, BoardRank: rank}
}

func applyConceptSnapshot(t *testing.T, store *SQLiteStore, date string, memberships ...Membership) {
	t.Helper()
	if err := store.ApplySnapshot(context.Background(), Snapshot{AsOf: date, Memberships: memberships}); err != nil {
		t.Fatalf("ApplySnapshot(%s): %v", date, err)
	}
}

func storedSpans(t *testing.T, dao *gorm.DB, secCode, boardCode string) []MembershipSpan {
	t.Helper()
	var spans []MembershipSpan
	if err := dao.Where("sec_code = ? AND board_code = ?", secCode, boardCode).
		Order("first_date ASC").Find(&spans).Error; err != nil {
		t.Fatal(err)
	}
	return spans
}

func TestClassifyBoardFourKindsAndVersionedAttributes(t *testing.T) {
	cases := []struct {
		name, want string
		rank, n    int
		attr       bool
	}{
		{name: "食品饮料", rank: 2, n: 500, want: BoardKindIndustry},
		{name: "固态电池", rank: 4, n: 80, want: BoardKindThemeConcept},
		{name: "人工智能", rank: 4, n: 221, want: BoardKindBroadConcept},
		{name: "国企改革", rank: 4, n: 80, want: BoardKindAttribute, attr: true},
		{name: "人工智能", rank: 4, n: 220, want: BoardKindThemeConcept},
	}
	for _, tc := range cases {
		kind, isAttr, isBroad := ClassifyBoard(tc.name, tc.rank, tc.n)
		if kind != tc.want || isAttr != tc.attr || isBroad != (tc.n > 220 && tc.rank > 3) {
			t.Fatalf("ClassifyBoard(%s, %d, %d) = %s, %v, %v", tc.name, tc.rank, tc.n, kind, isAttr, isBroad)
		}
	}
	wantWords := []string{"国企改革", "重组", "ST", "摘帽", "业绩预增", "扭亏", "高送转", "融资融券", "沪深股通", "低价", "破净", "次新", "举牌", "回购", "股权转让"}
	if AttributeLexiconVersion == "" {
		t.Fatal("attribute lexicon must be versioned")
	}
	for _, word := range wantWords {
		if !attributeWords[word] {
			t.Errorf("missing attribute word %q", word)
		}
	}
	if got := len(strings.Split(AttributeWordsV1, "|")); got != 15 {
		t.Fatalf("versioned attribute list size = %d, want 15", got)
	}
}

func TestSQLiteDailyDiffContinuationInsertionAndIdempotency(t *testing.T) {
	store, dao := newConceptTestStore(t)
	a := testMembership("sh600001", "BK0001", "固态电池", 4)
	b := testMembership("sh600002", "BK0001", "固态电池", 4)
	c := testMembership("sh600003", "BK0002", "食品饮料", 2)
	applyConceptSnapshot(t, store, "2026-11-24", a, b)
	applyConceptSnapshot(t, store, "2026-11-25", a, c)
	applyConceptSnapshot(t, store, "2026-11-25", a, c)

	aSpans := storedSpans(t, dao, a.SecCode, a.BoardCode)
	if len(aSpans) != 1 || aSpans[0].FirstDate != "2026-11-24" || aSpans[0].LastDate != "2026-11-25" {
		t.Fatalf("continued membership spans = %+v", aSpans)
	}
	bSpans := storedSpans(t, dao, b.SecCode, b.BoardCode)
	if len(bSpans) != 1 || bSpans[0].LastDate != "2026-11-24" {
		t.Fatalf("removed membership must retain its old last_date: %+v", bSpans)
	}
	cSpans := storedSpans(t, dao, c.SecCode, c.BoardCode)
	if len(cSpans) != 1 || cSpans[0].FirstDate != "2026-11-25" || cSpans[0].LastDate != "2026-11-25" {
		t.Fatalf("inserted membership spans = %+v", cSpans)
	}
	var total int64
	if err := dao.Model(&MembershipSpan{}).Count(&total).Error; err != nil || total != 3 {
		t.Fatalf("same-day replay must be idempotent, total=%d err=%v", total, err)
	}
}

func TestSQLiteRemovalAndRejoinCreatesTwoSpans(t *testing.T) {
	store, dao := newConceptTestStore(t)
	m := testMembership("sh600001", "BK0001", "固态电池", 4)
	applyConceptSnapshot(t, store, "2026-11-24", m)
	applyConceptSnapshot(t, store, "2026-11-25")
	applyConceptSnapshot(t, store, "2026-11-26", m)

	spans := storedSpans(t, dao, m.SecCode, m.BoardCode)
	if len(spans) != 2 {
		t.Fatalf("rejoin must open a second span: %+v", spans)
	}
	if spans[0].FirstDate != "2026-11-24" || spans[0].LastDate != "2026-11-24" ||
		spans[1].FirstDate != "2026-11-26" || spans[1].LastDate != "2026-11-26" {
		t.Fatalf("unexpected rejoin intervals: %+v", spans)
	}
}

func TestSQLiteHistoricalMembersAndBoardsReverseLookup(t *testing.T) {
	store, _ := newConceptTestStore(t)
	aTheme := testMembership("sh600001", "BK0001", "固态电池", 4)
	aIndustry := testMembership("sh600001", "BK0002", "食品饮料", 2)
	bTheme := testMembership("sh600002", "BK0001", "固态电池", 4)
	applyConceptSnapshot(t, store, "2026-11-24", aTheme, aIndustry, bTheme)
	applyConceptSnapshot(t, store, "2026-11-25", aTheme, aIndustry)

	for _, tc := range []struct {
		date string
		want int
	}{{"2026-11-23", 0}, {"2026-11-24", 2}, {"2026-11-25", 1}} {
		members, err := store.MembersAsOf(tc.date, "BK0001")
		if err != nil || len(members) != tc.want {
			t.Fatalf("MembersAsOf(%s) = %+v, %v; want %d", tc.date, members, err, tc.want)
		}
	}
	boards, err := store.BoardsOfStockAsOf("2026-11-25", "sh600001")
	if err != nil || len(boards) != 2 || boards[0].BoardRank != 4 || boards[1].BoardRank != 2 {
		t.Fatalf("BoardsOfStockAsOf = %+v, %v", boards, err)
	}
}

func TestSQLiteSchemaHasOnlyStructuredConceptColumns(t *testing.T) {
	store, dao := newConceptTestStore(t)
	applyConceptSnapshot(t, store, "2026-11-24", testMembership("sh600001", "BK0001", "固态电池", 4))
	for _, table := range []string{"board_meta", "concept_membership_span"} {
		if !dao.Migrator().HasTable(table) {
			t.Fatalf("missing table %s", table)
		}
	}
	for _, forbidden := range []string{"payload", "raw_json", "concepts_json", "snapshot_json"} {
		if dao.Migrator().HasColumn(&BoardMeta{}, forbidden) || dao.Migrator().HasColumn(&MembershipSpan{}, forbidden) {
			t.Fatalf("raw JSON column %q must not exist", forbidden)
		}
	}
	var meta BoardMeta
	if err := dao.First(&meta).Error; err != nil {
		t.Fatal(err)
	}
	if meta.BoardCode != "BK0001" || meta.BoardKind != BoardKindThemeConcept || meta.UpdatedAt != "2026-11-24" {
		t.Fatalf("unexpected board metadata: %+v", meta)
	}
	if got := fmt.Sprintf("%s|%s|%d", meta.BoardCode, meta.BoardName, 4); got != "BK0001|固态电池|4" {
		t.Fatalf("structured fields are not independently readable: %s", got)
	}
}
