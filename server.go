// server.go — POSTING HTTP 서버
//
// GET  /                      → 메인 UI (사진 목록 + 초안 목록)
// GET  /posting/photos        → 분석된 사진 목록 + 분석 데이터 (스킬용 JSON API)
// GET  /posting/img/{file}    → 이미지 서빙
// POST /posting/draft/save    → 초안 저장 (스킬이 호출)
// GET  /posting/drafts        → 저장된 초안 목록
// GET  /posting/draft/{id}    → 특정 초안 HTML 뷰
// DELETE /posting/draft/{id}  → 초안 삭제

package main

import (
	"net/http"
	"os"
	"path/filepath"
)

var (
	// slimPhotosDir — AI 분석용 축소 사진 저장 경로
	// 환경변수 SLIM_PHOTOS_DIR로 설정 (기본: ~/Photos/FTP/photos-slim)
	slimPhotosDir string

	draftsDir string
	uiDir     string
)

// AnalysisEntry — PHOTO 앱과 동일한 구조체 (읽기 전용)
type AnalysisEntry struct {
	AnalyzedAt string        `json:"analyzed_at"`
	Hidden     bool          `json:"hidden,omitempty"`
	Label      string        `json:"label"`
	Quality    QualityResult `json:"quality"`
	Content    ContentResult `json:"content"`
	Photo      PhotoFeedback `json:"photo"`
	EXIF       EXIFData      `json:"exif"`
}

type EXIFData struct {
	DateTaken    string `json:"date_taken"`
	ShutterSpeed string `json:"shutter_speed"`
	Aperture     string `json:"aperture"`
	ISO          string `json:"iso"`
	FocalLength  string `json:"focal_length"`
}

type QualityResult struct {
	Gloss         int    `json:"gloss"`
	Swirl         string `json:"swirl"`
	Contamination string `json:"contamination"`
	Coating       string `json:"coating"`
	Uniformity    string `json:"uniformity"`
	Summary       string `json:"summary"`
}

type ContentResult struct {
	Blog             bool   `json:"blog"`
	Instagram        bool   `json:"instagram"`
	Portfolio        bool   `json:"portfolio"`
	CaptionDirection string `json:"caption_direction"`
}

type PhotoFeedback struct {
	Composition string `json:"composition"`
	Angle       string `json:"angle"`
	Lighting    string `json:"lighting"`
	Focus       string `json:"focus"`
	TopTip      string `json:"top_tip"`
	Score       int    `json:"score"`
}

// PhotoItem — /posting/photos 응답 항목
type PhotoItem struct {
	Filename string        `json:"filename"`
	Analysis AnalysisEntry `json:"analysis"`
}

// Draft — 포스팅 초안
type Draft struct {
	ID        string   `json:"id"`
	GroupID   string   `json:"group_id"`
	Version   int      `json:"version"`
	Hidden    bool     `json:"hidden,omitempty"`
	CreatedAt string   `json:"created_at"`
	Title     string   `json:"title"`
	Body      string   `json:"body"`
	Tags      string   `json:"tags"`
	Photos    []string `json:"photos"`
}

// SaveDraftRequest — POST /posting/draft/save 바디
type SaveDraftRequest struct {
	GroupID string   `json:"group_id"` // 기존 그룹에 새 버전 추가 시 (없으면 신규 그룹)
	Title   string   `json:"title"`
	Body    string   `json:"body"`
	Tags    string   `json:"tags"`
	Photos  []string `json:"photos"`
}

func init() {
	home, _ := os.UserHomeDir()

	// 사진 경로
	if dir := os.Getenv("SLIM_PHOTOS_DIR"); dir != "" {
		slimPhotosDir = dir
	} else {
		slimPhotosDir = filepath.Join(home, "Photos", "FTP", "photos-slim")
	}

	// 데이터/UI 경로
	if dir := os.Getenv("POSTING_DATA_DIR"); dir != "" {
		draftsDir = filepath.Join(dir, "drafts")
		uiDir = filepath.Join(dir, "ui")
	} else {
		exe, _ := os.Executable()
		base := filepath.Dir(exe)
		draftsDir = filepath.Join(base, "drafts")
		uiDir = filepath.Join(base, "ui")
	}
	os.MkdirAll(draftsDir, 0755)
}

func runServer(port string) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte("ok"))
	})
	mux.HandleFunc("/포스팅", handleMain)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/포스팅", http.StatusFound)
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("/posting/photos", handlePhotos)
	mux.HandleFunc("/posting/img/", handleImg)
	mux.HandleFunc("/posting/draft/save", handleDraftSave)
	mux.HandleFunc("/posting/drafts", handleDraftList)
	mux.HandleFunc("/posting/draft-group/", handleDraftGroupDelete)
	mux.HandleFunc("/posting/draft/", handleDraft)
	mux.HandleFunc("/posting/events", handleSSE)
	mux.HandleFunc("/posting/photo-meta", handlePhotoMeta)
	mux.HandleFunc("/posting/kw-volume", handleKwVolume)
	mux.HandleFunc("/posting/kw-rank", handleKwRank)
	mux.HandleFunc("/posting/kw-history", handleKwHistory)
	mux.HandleFunc("/posting/export/body/", handleExportBody)
	mux.HandleFunc("/posting/export/photos/", handleExportPhotos)
	return http.ListenAndServe(":"+port, mux)
}
