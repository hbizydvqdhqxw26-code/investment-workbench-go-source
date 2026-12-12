package concepts

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	BoardKindIndustry       = "industry"
	BoardKindThemeConcept   = "theme_concept"
	BoardKindBroadConcept   = "broad_concept"
	BoardKindAttribute      = "attribute"
	BroadConceptMinMembers  = 220
	AttributeLexiconVersion = "2026-11-26.v1"
	AttributeWordsV1        = "国企改革|重组|ST|摘帽|业绩预增|扭亏|高送转|融资融券|沪深股通|低价|破净|次新|举牌|回购|股权转让"
)

var (
	boardCodePattern = regexp.MustCompile(`^BK[0-9]{4}$`)
	attributeWords   = func() map[string]bool {
		out := map[string]bool{}
		for _, word := range strings.Split(AttributeWordsV1, "|") {
			out[word] = true
		}
		return out
	}()
)

// BoardMeta is the stable Eastmoney board identity and its current classification.
type BoardMeta struct {
	BoardCode string `json:"boardCode" gorm:"column:board_code;primaryKey;size:8"`
	BoardName string `json:"boardName" gorm:"column:board_name;size:120"`
	BoardKind string `json:"boardKind" gorm:"column:board_kind;size:24;index"`
	IsAttr    bool   `json:"isAttr" gorm:"column:is_attr"`
	IsBroad   bool   `json:"isBroad" gorm:"column:is_broad"`
	UpdatedAt string `json:"updatedAt" gorm:"column:updated_at;size:10;index"`
}

func (BoardMeta) TableName() string { return "board_meta" }

// Membership is one parsed stock/board fact before it is applied to the span table.
type Membership struct {
	SecCode   string `json:"secCode"`
	BoardCode string `json:"boardCode"`
	BoardName string `json:"boardName"`
	BoardRank int    `json:"boardRank"`
}

// MembershipSpan is an SCD Type-2 validity interval. Rejoining after an absence inserts a new row.
type MembershipSpan struct {
	SecCode   string `json:"secCode" gorm:"column:sec_code;primaryKey;size:10"`
	BoardCode string `json:"boardCode" gorm:"column:board_code;primaryKey;size:8"`
	FirstDate string `json:"firstDate" gorm:"column:first_date;primaryKey;size:10"`
	BoardRank int    `json:"boardRank" gorm:"column:board_rank"`
	LastDate  string `json:"lastDate" gorm:"column:last_date;size:10;index"`
}

func (MembershipSpan) TableName() string { return "concept_membership_span" }

// ClassifyBoard applies the versioned attribute dictionary and the strict >220 broad-concept threshold.
func ClassifyBoard(boardName string, boardRank, memberCount int) (kind string, isAttr, isBroad bool) {
	if boardRank >= 1 && boardRank <= 3 {
		return BoardKindIndustry, false, false
	}
	isAttr = attributeWords[strings.TrimSpace(boardName)]
	isBroad = memberCount > BroadConceptMinMembers
	switch {
	case isAttr:
		return BoardKindAttribute, true, isBroad
	case isBroad:
		return BoardKindBroadConcept, false, true
	default:
		return BoardKindThemeConcept, false, false
	}
}

// SQLiteStore persists normalized concept facts in the application database.
type SQLiteStore struct {
	dao      func() *gorm.DB
	mu       sync.Mutex
	migrated map[*gorm.DB]bool
}

func NewSQLiteStore(dao func() *gorm.DB) *SQLiteStore {
	return &SQLiteStore{dao: dao, migrated: map[*gorm.DB]bool{}}
}

func (s *SQLiteStore) db() (*gorm.DB, error) {
	if s == nil || s.dao == nil {
		return nil, nil
	}
	dao := s.dao()
	if dao == nil {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.migrated[dao] {
		if err := dao.AutoMigrate(&BoardMeta{}, &MembershipSpan{}); err != nil {
			return nil, err
		}
		s.migrated[dao] = true
	}
	return dao, nil
}

func snapshotBoards(memberships []Membership) []BoardMeta {
	counts := map[string]int{}
	names := map[string]string{}
	ranks := map[string]int{}
	seen := map[string]bool{}
	for _, m := range memberships {
		key := m.SecCode + "|" + m.BoardCode
		if seen[key] {
			continue
		}
		seen[key] = true
		counts[m.BoardCode]++
		names[m.BoardCode] = strings.TrimSpace(m.BoardName)
		ranks[m.BoardCode] = m.BoardRank
	}
	codes := make([]string, 0, len(counts))
	for code := range counts {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	out := make([]BoardMeta, 0, len(codes))
	for _, code := range codes {
		kind, isAttr, isBroad := ClassifyBoard(names[code], ranks[code], counts[code])
		out = append(out, BoardMeta{
			BoardCode: code, BoardName: names[code], BoardKind: kind,
			IsAttr: isAttr, IsBroad: isBroad,
		})
	}
	return out
}

func normalizedMemberships(memberships []Membership) ([]Membership, error) {
	byPair := map[string]Membership{}
	for _, m := range memberships {
		m.SecCode = strings.TrimSpace(m.SecCode)
		m.BoardCode = strings.TrimSpace(m.BoardCode)
		m.BoardName = strings.TrimSpace(m.BoardName)
		if m.SecCode == "" || !boardCodePattern.MatchString(m.BoardCode) || m.BoardName == "" || m.BoardRank <= 0 {
			return nil, fmt.Errorf("invalid concept membership: %+v", m)
		}
		key := m.SecCode + "|" + m.BoardCode
		if old, ok := byPair[key]; ok && old != m {
			return nil, fmt.Errorf("conflicting concept membership %s", key)
		}
		byPair[key] = m
	}
	keys := make([]string, 0, len(byPair))
	for key := range byPair {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]Membership, 0, len(keys))
	for _, key := range keys {
		out = append(out, byPair[key])
	}
	return out, nil
}

// ApplySnapshot atomically diffs one complete daily snapshot into board metadata and validity spans.
func (s *SQLiteStore) ApplySnapshot(ctx context.Context, snap Snapshot) error {
	dao, err := s.db()
	if err != nil || dao == nil {
		return err
	}
	date := strings.TrimSpace(snap.AsOf)
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return fmt.Errorf("invalid concept snapshot date %q", snap.AsOf)
	}
	memberships, err := normalizedMemberships(snap.Memberships)
	if err != nil {
		return err
	}
	boards := snapshotBoards(memberships)
	return dao.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var previousDate string
		if err := tx.Model(&BoardMeta{}).Select("COALESCE(MAX(updated_at), '')").Scan(&previousDate).Error; err != nil {
			return err
		}
		if previousDate > date {
			return fmt.Errorf("concept snapshot %s precedes stored snapshot %s", date, previousDate)
		}
		for _, m := range memberships {
			var span MembershipSpan
			err := tx.Where("sec_code = ? AND board_code = ?", m.SecCode, m.BoardCode).
				Order("first_date DESC").Limit(1).First(&span).Error
			switch {
			case errors.Is(err, gorm.ErrRecordNotFound):
				span = MembershipSpan{SecCode: m.SecCode, BoardCode: m.BoardCode, BoardRank: m.BoardRank, FirstDate: date, LastDate: date}
				if err := tx.Create(&span).Error; err != nil {
					return err
				}
			case err != nil:
				return err
			case span.LastDate == date:
				if err := tx.Model(&MembershipSpan{}).
					Where("sec_code = ? AND board_code = ? AND first_date = ?", span.SecCode, span.BoardCode, span.FirstDate).
					Update("board_rank", m.BoardRank).Error; err != nil {
					return err
				}
			case previousDate != "" && span.FirstDate <= previousDate && span.LastDate >= previousDate:
				if err := tx.Model(&MembershipSpan{}).
					Where("sec_code = ? AND board_code = ? AND first_date = ?", span.SecCode, span.BoardCode, span.FirstDate).
					Updates(map[string]any{"last_date": date, "board_rank": m.BoardRank}).Error; err != nil {
					return err
				}
			default:
				span = MembershipSpan{SecCode: m.SecCode, BoardCode: m.BoardCode, BoardRank: m.BoardRank, FirstDate: date, LastDate: date}
				if err := tx.Create(&span).Error; err != nil {
					return err
				}
			}
		}
		for _, board := range boards {
			board.UpdatedAt = date
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "board_code"}},
				DoUpdates: clause.AssignmentColumns([]string{"board_name", "board_kind", "is_attr", "is_broad", "updated_at"}),
			}).Create(&board).Error; err != nil {
				return err
			}
		}
		return tx.Model(&BoardMeta{}).Where("updated_at <> ?", date).Update("updated_at", date).Error
	})
}

func validAsOf(date string) error {
	_, err := time.Parse("2006-01-02", strings.TrimSpace(date))
	return err
}

// MembersAsOf returns the exact historical board constituency, ordered by security code.
func (s *SQLiteStore) MembersAsOf(date, boardCode string) ([]MembershipSpan, error) {
	dao, err := s.db()
	if err != nil || dao == nil {
		return nil, err
	}
	if err := validAsOf(date); err != nil {
		return nil, fmt.Errorf("invalid as-of date %q", date)
	}
	var out []MembershipSpan
	err = dao.Where("board_code = ? AND first_date <= ? AND last_date >= ?", boardCode, date, date).
		Order("sec_code ASC").Find(&out).Error
	return out, err
}

// BoardsOfStockAsOf returns all historical board memberships of one stock, ordered by board code.
func (s *SQLiteStore) BoardsOfStockAsOf(date, secCode string) ([]MembershipSpan, error) {
	dao, err := s.db()
	if err != nil || dao == nil {
		return nil, err
	}
	if err := validAsOf(date); err != nil {
		return nil, fmt.Errorf("invalid as-of date %q", date)
	}
	var out []MembershipSpan
	err = dao.Where("sec_code = ? AND first_date <= ? AND last_date >= ?", secCode, date, date).
		Order("board_code ASC").Find(&out).Error
	return out, err
}
