package dbquery_test

import (
	"path/filepath"
	"testing"

	"github.com/curtisnewbie/miso/middleware/dbquery"
	"github.com/curtisnewbie/miso/miso"
	gormsqlite "gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type cursorRow struct {
	Col1 int `gorm:"column:col1"`
	Col2 int `gorm:"column:col2"`
}

func (cursorRow) TableName() string { return "cursor_row" }

func TestIterateAllByOffset2CompositeCursor(t *testing.T) {
	db, err := gorm.Open(gormsqlite.Open(filepath.Join(t.TempDir(), "iter.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&cursorRow{}); err != nil {
		t.Fatal(err)
	}
	rail := miso.EmptyRail()

	tests := []struct {
		name  string
		rows  [][2]int
		limit int
	}{
		{name: "col2 decreases when col1 advances", rows: [][2]int{{1, 10}, {1, 20}, {2, 5}}, limit: 2},
		{name: "single row per page", rows: [][2]int{{1, 1}, {1, 2}, {1, 3}, {2, 0}, {2, 9}, {3, 1}}, limit: 1},
		{name: "single row", rows: [][2]int{{5, 5}}, limit: 10},
		{name: "limit above row count", rows: [][2]int{{1, 9}, {2, 8}, {3, 7}}, limit: 100},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := db.Exec("delete from cursor_row").Error; err != nil {
				t.Fatal(err)
			}
			for _, r := range tt.rows {
				if err := db.Exec("insert into cursor_row (col1, col2) values (?, ?)", r[0], r[1]).Error; err != nil {
					t.Fatal(err)
				}
			}

			var got [][2]int
			err := dbquery.IterateAllByOffset2(rail, db, dbquery.IterateByOffset2Param[cursorRow, int, int]{
				OffsetCol1: "col1",
				OffsetCol2: "col2",
				Limit:      tt.limit,
				BuildQuery: func(rail miso.Rail, q *dbquery.Query) *dbquery.Query {
					return q.Table("cursor_row")
				},
				GetOffset: func(v cursorRow) (int, int) {
					return v.Col1, v.Col2
				},
				ForEachPage: func(p []cursorRow) (stop bool, err error) {
					for _, v := range p {
						got = append(got, [2]int{v.Col1, v.Col2})
					}
					return false, nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}

			if len(got) != len(tt.rows) {
				t.Fatalf("want %d rows in order %v, got %d rows %v", len(tt.rows), tt.rows, len(got), got)
			}
			for i := range tt.rows {
				if got[i] != tt.rows[i] {
					t.Fatalf("row %d: want %v, got %v (all rows: %v)", i, tt.rows[i], got[i], got)
				}
			}
		})
	}
}
