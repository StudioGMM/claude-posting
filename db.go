// db.go — PHOTO 앱의 로컬 SQLite DB 읽기 (읽기 전용)
//
// DB 경로: PHOTO_DB_PATH 환경변수 또는 기본값 (실행 파일 위치의 ../PHOTO/photos.db 에 해당하는 곳)

package main

import (
	"database/sql"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sync"

	_ "modernc.org/sqlite"
)

var (
	photoDB     *sql.DB
	photoDBOnce sync.Once
)

func photoDBPath() string {
	if p := os.Getenv("PHOTO_DB_PATH"); p != "" {
		return p
	}
	// 기본: 실행 파일과 같은 상위 디렉토리의 PHOTO/photos.db
	exe, _ := os.Executable()
	return filepath.Join(filepath.Dir(filepath.Dir(exe)), "PHOTO", "photos.db")
}

func getPhotoDB() *sql.DB {
	photoDBOnce.Do(func() {
		db, err := sql.Open("sqlite", photoDBPath())
		if err != nil {
			log.Printf("PHOTO DB 열기 실패: %v", err)
			return
		}
		db.SetMaxOpenConns(1)
		photoDB = db
		log.Printf("PHOTO DB 연결: %s", photoDBPath())
	})
	return photoDB
}

func loadAnalysisDB() (map[string]AnalysisEntry, error) {
	db := getPhotoDB()
	if db == nil {
		return map[string]AnalysisEntry{}, nil
	}
	rows, err := db.Query("SELECT filename, data FROM photos")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := map[string]AnalysisEntry{}
	for rows.Next() {
		var filename, data string
		if err := rows.Scan(&filename, &data); err != nil {
			continue
		}
		var entry AnalysisEntry
		if err := json.Unmarshal([]byte(data), &entry); err != nil {
			continue
		}
		result[filename] = entry
	}
	return result, rows.Err()
}
