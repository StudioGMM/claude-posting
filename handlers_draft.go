package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// handleDraftSave — POST /posting/draft/save
func handleDraftSave(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", 405)
		return
	}
	var req SaveDraftRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("파싱 실패: %v", err), 400)
		return
	}
	if req.Title == "" || req.Body == "" {
		http.Error(w, "title, body 필수", 400)
		return
	}

	id := time.Now().Format("20060102-150405")

	groupID := req.GroupID
	version := 1
	if groupID != "" {
		version = dbMaxVersionInGroup(groupID) + 1
	} else {
		groupID = id
	}

	draft := Draft{
		ID:        id,
		GroupID:   groupID,
		Version:   version,
		CreatedAt: time.Now().Format("2006-01-02 15:04"),
		Title:     req.Title,
		Body:      req.Body,
		Tags:      req.Tags,
		Photos:    req.Photos,
	}

	if err := dbSaveDraft(draft); err != nil {
		http.Error(w, fmt.Sprintf("저장 실패: %v", err), 500)
		return
	}
	dbPruneGroup(groupID, 8)

	log.Printf("초안 저장: %s v%d (%s)", id, version, req.Title)
	sseBroker.broadcast("reload")
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "id": id, "group_id": groupID, "version": version})
}

// handleDraftList — GET /posting/drafts
func handleDraftList(w http.ResponseWriter, r *http.Request) {
	drafts, err := dbListDrafts()
	if err != nil {
		http.Error(w, fmt.Sprintf("목록 조회 실패: %v", err), 500)
		return
	}
	if drafts == nil {
		drafts = []Draft{}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(drafts)
}

// handleDraftGroupDelete — DELETE /posting/draft-group/{groupID}
func handleDraftGroupDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		http.Error(w, "DELETE only", 405)
		return
	}
	groupID := strings.TrimPrefix(r.URL.Path, "/posting/draft-group/")
	if groupID == "" {
		http.Error(w, "invalid", 400)
		return
	}
	if err := dbHideGroup(groupID); err != nil {
		http.Error(w, fmt.Sprintf("삭제 실패: %v", err), 500)
		return
	}
	sseBroker.broadcast("reload")
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"ok":true}`)
}

// handleDraft — GET /posting/draft/{id}
func handleDraft(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/posting/draft/")
	if id == "" {
		http.Error(w, "invalid id", 400)
		return
	}

	d, err := dbGetDraft(id)
	if err == sql.ErrNoRows {
		http.Error(w, "초안 없음", 404)
		return
	} else if err != nil {
		http.Error(w, "조회 오류", 500)
		return
	}

	if r.Header.Get("Accept") == "application/json" || r.URL.Query().Get("fmt") == "json" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(d)
		return
	}

	renderDraftHTML(w, d)
}

// loadGroupVersions — renderDraftHTML 에서 사용 (버전 오름차순)
func loadGroupVersions(groupID string) []Draft {
	versions, _ := dbGetGroupVersions(groupID)
	return versions
}

func renderDraftHTML(w http.ResponseWriter, d Draft) {
	analysisDB, _ := loadAnalysisDB()

	versions := loadGroupVersions(d.GroupID)
	var versionNav string
	if len(versions) > 1 {
		versionNav = `<div class="ver-nav">`
		for _, v := range versions {
			if v.ID == d.ID {
				versionNav += fmt.Sprintf(`<span class="ver-cur">▶ v%d</span>`, v.Version)
			} else {
				versionNav += fmt.Sprintf(`<a href="/posting/draft/%s" class="ver-link">v%d</a>`, v.ID, v.Version)
			}
		}
		versionNav += `</div>`
	}

	rawSections := strings.Split(d.Body, "\n---\n")
	var sections []string
	for _, s := range rawSections {
		s = strings.TrimSpace(s)
		if s != "" {
			sections = append(sections, s)
		}
	}

	var content string
	maxLen := len(sections)
	if len(d.Photos) > maxLen {
		maxLen = len(d.Photos)
	}
	for i := 0; i < maxLen; i++ {
		if i < len(d.Photos) {
			photoFile := d.Photos[i]
			dateLine := ""
			if entry, ok := analysisDB[photoFile]; ok && entry.EXIF.DateTaken != "" {
				dateLine = fmt.Sprintf(`<div class="photo-date">📅 %s</div>`, entry.EXIF.DateTaken)
			}
			content += fmt.Sprintf(`
<div class="photo-block">
  <img src="/posting/img/%s">%s
</div>`, photoFile, dateLine)
		}
		if i < len(sections) {
			sec := sections[i]
			firstNL := strings.Index(sec, "\n\n")
			var textHTML string
			if firstNL >= 0 {
				title := sec[:firstNL]
				rest := sec[firstNL+2:]
				var titleHTML string
				if !strings.HasPrefix(title, "[DSC") {
					titleHTML = fmt.Sprintf(`<span class="sub-heading">%s</span>`, strings.ReplaceAll(title, "\n", "<br>"))
				} else {
					titleHTML = strings.ReplaceAll(title, "\n", "<br>")
				}
				textHTML = titleHTML + "<br><br><br>" + strings.ReplaceAll(rest, "\n", "<br>")
			} else {
				textHTML = strings.ReplaceAll(sec, "\n", "<br>")
			}
			content += fmt.Sprintf(`<div class="text-block">%s<br><br></div>`, textHTML)
		}
	}

	html := fmt.Sprintf(`<!DOCTYPE html>
<html lang="ko">
<head>
<meta charset="UTF-8">
<title>%s</title>
<style>
* { box-sizing: border-box; margin: 0; padding: 0; }
body { font-family: -apple-system, sans-serif; background: #0f0f0f; color: #eee; max-width: 860px; margin: 0 auto; padding: 48px 24px; font-size: 17px; line-height: 1.9; }
h1 { font-size: 26px; color: #fff; margin-bottom: 6px; }
.meta { font-size: 13px; color: #555; margin-bottom: 36px; }
.photo-block { margin-top: 20px; margin-bottom: 0; }
.photo-block img { width: 100%%; border-radius: 12px 12px 0 0; display: block; }
.photo-date { font-size: 12px; color: #555; padding: 6px 12px; background: #111; }
.text-block { background: #1a1a1a; padding: 28px 32px; border-radius: 0 0 12px 12px; color: #ddd; margin-bottom: 0; }
.sub-heading { font-size: 19px; font-weight: 600; color: #fff; }
.tags-section { margin-top: 40px; padding: 24px 28px; background: #1a1a1a; border-radius: 12px; }
.tags-section h2 { font-size: 13px; color: #666; text-transform: uppercase; letter-spacing: .08em; margin-bottom: 12px; }
.tags { color: #5b9cf6; font-size: 15px; line-height: 2; }
.copy-btn { margin-top: 14px; padding: 9px 18px; background: #2a2a2a; color: #ccc; border: none; border-radius: 7px; font-size: 13px; cursor: pointer; }
.copy-btn:hover { background: #333; color: #fff; }
.copy-all-btn { margin-top: 10px; margin-bottom: 32px; padding: 10px 22px; background: #e74c3c; color: #fff; border: none; border-radius: 8px; font-size: 14px; cursor: pointer; font-weight: 600; }
.copy-all-btn:hover { background: #c0392b; }
.back { display: inline-block; margin-bottom: 28px; color: #666; text-decoration: none; font-size: 14px; }
.back:hover { color: #fff; }
.ver-nav { display: flex; align-items: center; gap: 8px; margin-bottom: 20px; flex-wrap: wrap; }
.ver-link { font-size: 13px; padding: 4px 12px; border-radius: 12px; background: #2a2a2a; color: #888; text-decoration: none; }
.ver-link:hover { background: #333; color: #ccc; }
.ver-cur { font-size: 13px; padding: 4px 12px; border-radius: 12px; background: #e74c3c; color: #fff; font-weight: 600; }
</style>
</head>
<body>
<a href="/" class="back">← 목록으로</a>
%s
<h1 id="title-text">%s</h1>
<div class="meta">%s</div>

<button class="copy-all-btn" onclick="copyAll()">📋 본문 전체 복사</button>

<div id="all-content">%s</div>

<div class="tags-section">
  <h2>해시태그</h2>
  <div class="tags" id="tags-text">%s</div>
  <button class="copy-btn" onclick="copyEl('tags-text')">복사</button>
</div>

<script>
const es = new EventSource('/posting/events');
es.onmessage = e => { if (e.data === 'reload') location.reload(); };
function copyEl(id) {
  navigator.clipboard.writeText(document.getElementById(id).innerText)
    .then(() => alert('복사됨!'));
}
function copyAll() {
  const blocks = document.querySelectorAll('.text-block');
  let text = '';
  blocks.forEach(b => { text += b.innerText + '\n\n'; });
  navigator.clipboard.writeText(text.trim()).then(() => alert('본문 복사됨!'));
}
</script>
</body>
</html>`, d.Title, versionNav, d.Title, d.CreatedAt, content, d.Tags)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, html)
}

// ─── 내보내기 공통 유틸 ───────────────────────────────────────────────────────

func sanitizeFilename(s string) string {
	var r []rune
	for _, c := range s {
		switch c {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			r = append(r, '_')
		default:
			r = append(r, c)
		}
	}
	result := string(r)
	if len(result) > 60 {
		result = result[:60]
	}
	return result
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func resolvePhotoPath(name string) string {
	full := filepath.Join(slimPhotosDir, name)
	if _, err := os.Stat(full); err == nil {
		return full
	}
	prefix := strings.TrimSuffix(name, filepath.Ext(name))
	matches, _ := filepath.Glob(filepath.Join(slimPhotosDir, prefix+"*"))
	if len(matches) > 0 {
		return matches[0]
	}
	return ""
}

// handleExportBody — POST /posting/export/body/{id}
// 데스크탑에 본문 .txt 저장
func handleExportBody(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/posting/export/body/")
	d, err := dbGetDraft(id)
	if err != nil {
		http.Error(w, "초안 없음", 404)
		return
	}
	home, _ := os.UserHomeDir()
	safeTitle := sanitizeFilename(d.Title)
	fname := fmt.Sprintf("%s_v%d.txt", safeTitle, d.Version)
	dest := filepath.Join(home, "Desktop", fname)
	if err := os.WriteFile(dest, []byte(d.Body), 0644); err != nil {
		http.Error(w, "저장 실패", 500)
		return
	}
	log.Printf("본문 내보내기: %s", dest)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "filename": fname})
}

// handleExportPhotos — POST /posting/export/photos/{id}
// 데스크탑에 폴더 생성 후 사진 복사
func handleExportPhotos(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/posting/export/photos/")
	d, err := dbGetDraft(id)
	if err != nil {
		http.Error(w, "초안 없음", 404)
		return
	}
	if len(d.Photos) == 0 {
		http.Error(w, "사진 없음", 400)
		return
	}
	home, _ := os.UserHomeDir()
	safeTitle := sanitizeFilename(d.Title)
	folderName := fmt.Sprintf("%s_v%d_사진", safeTitle, d.Version)
	destDir := filepath.Join(home, "Desktop", folderName)
	if err := os.MkdirAll(destDir, 0755); err != nil {
		http.Error(w, "폴더 생성 실패", 500)
		return
	}
	copied := 0
	seq := 1
	for _, name := range d.Photos {
		src := resolvePhotoPath(name)
		if src == "" {
			continue
		}
		dst := filepath.Join(destDir, fmt.Sprintf("%02d_%s", seq, filepath.Base(src)))
		if err := copyFile(src, dst); err == nil {
			copied++
			seq++
		}
	}
	log.Printf("사진 내보내기: %s (%d장)", destDir, copied)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "folder": folderName, "copied": copied})
}
