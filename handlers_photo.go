package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// handlePhotoMeta — GET /posting/photo-meta?files=DSC04925.jpg,DSC04926.jpg
func handlePhotoMeta(w http.ResponseWriter, r *http.Request) {
	files := strings.Split(r.URL.Query().Get("files"), ",")
	db, err := loadAnalysisDB()
	if err != nil {
		http.Error(w, "DB 로드 실패", 500)
		return
	}
	type MetaItem struct {
		File  string `json:"file"`
		Date  string `json:"date"`
		Label string `json:"label"`
		Score int    `json:"score"`
	}
	var result []MetaItem
	for _, f := range files {
		f = strings.TrimSpace(f)
		m := MetaItem{File: f}
		// DB 키: 확장자 있는 형태(DSC04925.jpg) 우선, 없으면 확장자 제거 키 시도
		var entry AnalysisEntry
		var found bool
		if e, ok := db[f]; ok {
			entry, found = e, true
		} else if e, ok := db[strings.TrimSuffix(f, filepath.Ext(f))]; ok {
			entry, found = e, true
		} else {
			// prefix 매칭: DSC04888.jpg → DSC04888_설명.jpg 형태 탐색
			prefix := strings.TrimSuffix(f, filepath.Ext(f))
			for key, e := range db {
				if strings.HasPrefix(key, prefix) {
					entry, found = e, true
					break
				}
			}
		}
		if found {
			m.Label = entry.Label
			m.Score = entry.Photo.Score
			m.Date = entry.EXIF.DateTaken
			if m.Date == "" {
				m.Date = entry.AnalyzedAt
			}
		}
		result = append(result, m)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

// usedPhotos — drafts DB에서 사용된 사진 파일명 집합
func usedPhotos() map[string]bool {
	return dbUsedPhotos()
}

// handlePhotos — GET /posting/photos?unused=1
func handlePhotos(w http.ResponseWriter, r *http.Request) {
	db, err := loadAnalysisDB()
	if err != nil {
		http.Error(w, fmt.Sprintf("photos DB 로드 실패: %v", err), 500)
		return
	}

	onlyUnused := r.URL.Query().Get("unused") == "1"
	used := usedPhotos()

	var items []PhotoItem
	for filename, entry := range db {
		if entry.Hidden {
			continue
		}
		if onlyUnused && used[filename] {
			continue
		}
		items = append(items, PhotoItem{Filename: filename, Analysis: entry})
	}

	// 최신순 정렬 (파일명 기준)
	sort.Slice(items, func(i, j int) bool {
		return items[i].Filename > items[j].Filename
	})

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"count": len(items),
		"items": items,
	})
}

// handleImg — GET /posting/img/{filename}
// DSC04888.jpg 형태로 요청 시 prefix 매칭으로 실제 파일 찾음
func handleImg(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/posting/img/")
	if name == "" || strings.Contains(name, "..") {
		http.Error(w, "invalid", 400)
		return
	}
	full := filepath.Join(slimPhotosDir, name)
	// 정확한 파일이 존재하면 바로 서빙
	if _, err := os.Stat(full); err == nil {
		http.ServeFile(w, r, full)
		return
	}
	// 확장자 없는 prefix(DSC04888)로 glob 매칭
	prefix := strings.TrimSuffix(name, filepath.Ext(name))
	matches, _ := filepath.Glob(filepath.Join(slimPhotosDir, prefix+"*"))
	if len(matches) > 0 {
		http.ServeFile(w, r, matches[0])
		return
	}
	http.NotFound(w, r)
}
