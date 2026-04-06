// drafts_db.go — 초안 SQLite DB
// schema: drafts (id, group_id, version, hidden, created_at, title, body, tags, photos)
// 기존 JSON 파일 → 자동 마이그레이션

package main

import (
	"database/sql"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	_ "modernc.org/sqlite"
)

var (
	draftDB     *sql.DB
	draftDBOnce sync.Once
)

func draftDBPath() string {
	if dir := os.Getenv("POSTING_DATA_DIR"); dir != "" {
		return filepath.Join(dir, "drafts.db")
	}
	exe, _ := os.Executable()
	return filepath.Join(filepath.Dir(exe), "drafts.db")
}

func getDraftDB() *sql.DB {
	draftDBOnce.Do(func() {
		db, err := sql.Open("sqlite", draftDBPath())
		if err != nil {
			log.Printf("drafts DB 열기 실패: %v", err)
			return
		}
		db.SetMaxOpenConns(1)
		_, err = db.Exec(`CREATE TABLE IF NOT EXISTS drafts (
			id         TEXT PRIMARY KEY,
			group_id   TEXT NOT NULL,
			version    INTEGER NOT NULL DEFAULT 1,
			hidden     INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			title      TEXT NOT NULL,
			body       TEXT NOT NULL,
			tags       TEXT,
			photos     TEXT NOT NULL DEFAULT '[]'
		)`)
		if err != nil {
			log.Printf("drafts 테이블 생성 실패: %v", err)
			db.Close()
			return
		}
		draftDB = db
		log.Printf("drafts DB 초기화 완료: %s", draftDBPath())
		go migrateJSONDrafts()
	})
	return draftDB
}

// migrateJSONDrafts — drafts/ 폴더의 JSON 파일을 SQLite로 이전
func migrateJSONDrafts() {
	db := draftDB
	if db == nil {
		return
	}
	var count int
	db.QueryRow("SELECT COUNT(*) FROM drafts").Scan(&count)
	if count > 0 {
		log.Printf("drafts DB 이미 %d개 — JSON 마이그레이션 건너뜀", count)
		return
	}

	entries, _ := os.ReadDir(draftsDir)
	tx, err := db.Begin()
	if err != nil {
		return
	}
	stmt, err := tx.Prepare(`INSERT OR IGNORE INTO drafts
		(id, group_id, version, hidden, created_at, title, body, tags, photos)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		tx.Rollback()
		return
	}
	defer stmt.Close()

	migrated := 0
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(draftsDir, e.Name()))
		if err != nil {
			continue
		}
		var d Draft
		if err := json.Unmarshal(data, &d); err != nil {
			continue
		}
		if d.Version == 0 {
			d.Version = 1
		}
		if d.GroupID == "" {
			d.GroupID = d.ID
		}
		photos, _ := json.Marshal(d.Photos)
		hidden := 0
		if d.Hidden {
			hidden = 1
		}
		if _, err := stmt.Exec(d.ID, d.GroupID, d.Version, hidden, d.CreatedAt, d.Title, d.Body, d.Tags, string(photos)); err == nil {
			migrated++
		}
	}
	if err := tx.Commit(); err != nil {
		log.Printf("drafts 마이그레이션 커밋 실패: %v", err)
		return
	}
	log.Printf("drafts JSON → SQLite 마이그레이션 완료: %d개", migrated)
}

// dbSaveDraft — 초안 저장 (INSERT OR REPLACE)
func dbSaveDraft(d Draft) error {
	db := getDraftDB()
	photos, _ := json.Marshal(d.Photos)
	hidden := 0
	if d.Hidden {
		hidden = 1
	}
	_, err := db.Exec(`INSERT OR REPLACE INTO drafts
		(id, group_id, version, hidden, created_at, title, body, tags, photos)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ID, d.GroupID, d.Version, hidden, d.CreatedAt, d.Title, d.Body, d.Tags, string(photos))
	return err
}

// dbListDrafts — hidden=false 초안 전체 (최신순)
func dbListDrafts() ([]Draft, error) {
	db := getDraftDB()
	rows, err := db.Query(`SELECT id, group_id, version, hidden, created_at, title, body, tags, photos
		FROM drafts WHERE hidden=0 ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanDrafts(rows)
}

// dbGetDraft — ID로 단일 초안 조회
func dbGetDraft(id string) (Draft, error) {
	db := getDraftDB()
	row := db.QueryRow(`SELECT id, group_id, version, hidden, created_at, title, body, tags, photos
		FROM drafts WHERE id=?`, id)
	var d Draft
	var hiddenInt int
	var photosJSON string
	err := row.Scan(&d.ID, &d.GroupID, &d.Version, &hiddenInt, &d.CreatedAt, &d.Title, &d.Body, &d.Tags, &photosJSON)
	if err != nil {
		return d, err
	}
	d.Hidden = hiddenInt == 1
	json.Unmarshal([]byte(photosJSON), &d.Photos)
	return d, nil
}

// dbGetGroupVersions — 같은 그룹의 모든 버전 (버전 오름차순)
func dbGetGroupVersions(groupID string) ([]Draft, error) {
	db := getDraftDB()
	rows, err := db.Query(`SELECT id, group_id, version, hidden, created_at, title, body, tags, photos
		FROM drafts WHERE group_id=? ORDER BY version ASC`, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanDrafts(rows)
}

// dbMaxVersionInGroup — 그룹 내 최대 버전 번호
func dbMaxVersionInGroup(groupID string) int {
	db := getDraftDB()
	var v int
	db.QueryRow("SELECT COALESCE(MAX(version),0) FROM drafts WHERE group_id=?", groupID).Scan(&v)
	return v
}

// dbPruneGroup — 그룹 내 버전을 keep개까지만 보관, 오래된 것부터 hidden=true
func dbPruneGroup(groupID string, keep int) error {
	db := getDraftDB()
	rows, err := db.Query("SELECT id, version FROM drafts WHERE group_id=? AND hidden=0 ORDER BY version ASC", groupID)
	if err != nil {
		return err
	}
	type vrow struct{ id string; version int }
	var all []vrow
	for rows.Next() {
		var r vrow
		rows.Scan(&r.id, &r.version)
		all = append(all, r)
	}
	rows.Close()
	if len(all) <= keep {
		return nil
	}
	// 1의 자리가 1인 버전(v1, v11, v21...)은 항상 보관
	var pinned, deletable []vrow
	for _, r := range all {
		if r.version%10 == 1 {
			pinned = append(pinned, r)
		} else {
			deletable = append(deletable, r)
		}
	}
	// pinned를 제외한 나머지에서 keep 개수 맞추기
	remaining := keep - len(pinned)
	if remaining < 0 {
		remaining = 0
	}
	if len(deletable) <= remaining {
		return nil
	}
	for _, r := range deletable[:len(deletable)-remaining] {
		db.Exec("UPDATE drafts SET hidden=1 WHERE id=?", r.id)
	}
	return nil
}

// dbHideGroup — 그룹 전체 hidden=true
func dbHideGroup(groupID string) error {
	db := getDraftDB()
	_, err := db.Exec("UPDATE drafts SET hidden=1 WHERE group_id=?", groupID)
	return err
}

// dbUsedPhotos — 사용된 사진 파일명 집합
func dbUsedPhotos() map[string]bool {
	db := getDraftDB()
	used := map[string]bool{}
	rows, err := db.Query("SELECT photos FROM drafts WHERE hidden=0")
	if err != nil {
		return used
	}
	defer rows.Close()
	for rows.Next() {
		var photosJSON string
		if rows.Scan(&photosJSON) == nil {
			var photos []string
			if json.Unmarshal([]byte(photosJSON), &photos) == nil {
				for _, p := range photos {
					used[p] = true
				}
			}
		}
	}
	return used
}

func scanDrafts(rows *sql.Rows) ([]Draft, error) {
	var drafts []Draft
	for rows.Next() {
		var d Draft
		var hiddenInt int
		var photosJSON string
		if err := rows.Scan(&d.ID, &d.GroupID, &d.Version, &hiddenInt, &d.CreatedAt, &d.Title, &d.Body, &d.Tags, &photosJSON); err != nil {
			continue
		}
		d.Hidden = hiddenInt == 1
		json.Unmarshal([]byte(photosJSON), &d.Photos)
		drafts = append(drafts, d)
	}
	return drafts, rows.Err()
}
