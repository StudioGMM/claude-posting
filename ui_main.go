package main

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
)

// handleMain — GET / → 메인 UI
func handleMain(w http.ResponseWriter, r *http.Request) {

	db, err := loadAnalysisDB()
	if err != nil {
		http.Error(w, fmt.Sprintf("analysis.json 로드 실패: %v", err), 500)
		return
	}

	used := usedPhotos()

	// 사진 목록 (파일명 오름차순 = 시간순)
	type photoRow struct {
		Filename  string
		Label     string
		Score     int
		Blog      bool
		Used      bool
		DateTaken string
	}
	var photos []photoRow
	for filename, entry := range db {
		photos = append(photos, photoRow{
			Filename:  filename,
			Label:     entry.Label,
			Score:     entry.Photo.Score,
			Blog:      entry.Content.Blog,
			Used:      used[filename],
			DateTaken: entry.EXIF.DateTaken,
		})
	}
	sort.Slice(photos, func(i, j int) bool {
		return photos[i].Filename < photos[j].Filename // 오래된 것 먼저 (시간순)
	})

	// label → 키워드 집합
	labelWords := func(label string) map[string]bool {
		words := map[string]bool{}
		for _, w := range strings.Split(label, "_") {
			if len(w) > 1 {
				words[w] = true
			}
		}
		return words
	}
	// 키워드 겹침 비율 (0~1)
	wordOverlap := func(a, b map[string]bool) float64 {
		if len(a) == 0 || len(b) == 0 {
			return 0
		}
		shared := 0
		for w := range a {
			if b[w] {
				shared++
			}
		}
		total := len(a)
		if len(b) > total {
			total = len(b)
		}
		return float64(shared) / float64(total)
	}

	// 날짜별 그룹 → 날짜 내 맥락별 서브그룹
	type ctxGroup struct {
		Photos []photoRow
	}
	type dateGroup struct {
		Date   string
		Groups []ctxGroup
	}

	dateMap := map[string]*dateGroup{}
	var dateOrder []string

	for i, p := range photos {
		date := p.DateTaken
		if date == "" {
			date = "날짜 없음"
		}
		if _, exists := dateMap[date]; !exists {
			dateMap[date] = &dateGroup{Date: date}
			dateOrder = append(dateOrder, date)
		}
		dg := dateMap[date]

		if len(dg.Groups) == 0 {
			dg.Groups = append(dg.Groups, ctxGroup{})
		}

		// 맥락 전환 감지: 이전 사진과 키워드 겹침 < 25% → 새 그룹
		if i > 0 {
			prev := photos[i-1]
			if prev.DateTaken == date || (prev.DateTaken == "" && date == "날짜 없음") {
				overlap := wordOverlap(labelWords(prev.Label), labelWords(p.Label))
				if overlap < 0.25 {
					dg.Groups = append(dg.Groups, ctxGroup{})
				}
			}
		}
		last := &dg.Groups[len(dg.Groups)-1]
		last.Photos = append(last.Photos, p)
	}

	// 날짜 내 서브그룹 5장 미만이면 앞 그룹과 합치기
	for _, dg := range dateMap {
		var merged []ctxGroup
		for _, g := range dg.Groups {
			if len(merged) > 0 && len(g.Photos) < 5 {
				merged[len(merged)-1].Photos = append(merged[len(merged)-1].Photos, g.Photos...)
			} else {
				merged = append(merged, g)
			}
		}
		dg.Groups = merged
	}

	// 날짜 내림차순 정렬
	sort.Sort(sort.Reverse(sort.StringSlice(dateOrder)))

	// 사진 목록 HTML (날짜 → 맥락 서브그룹)
	photoGroupID := 0
	var photoRows string
	for _, date := range dateOrder {
		dg := dateMap[date]
		totalInDate := 0
		for _, g := range dg.Groups {
			totalInDate += len(g.Photos)
		}
		photoRows += fmt.Sprintf(`<div class="date-header" onclick="toggleDate('%s')">
  <span>📅 %s</span><span class="date-count">%d장 ▾</span>
</div>
<div class="date-section" id="date-%s">`, date, date, totalInDate, date)

		for gi, g := range dg.Groups {
			photoGroupID++
			gid := fmt.Sprintf("ctx-%d", photoGroupID)
			ctxLabel := ""
			if len(g.Photos) > 0 {
				// 그룹 대표 라벨: 첫 사진 label에서 앞 2단어
				parts := strings.Split(g.Photos[0].Label, "_")
				if len(parts) > 2 {
					ctxLabel = strings.Join(parts[1:3], " ")
				} else {
					ctxLabel = g.Photos[0].Label
				}
			}
			if len(dg.Groups) > 1 {
				photoRows += fmt.Sprintf(`<div class="ctx-header" onclick="toggleCtx('%s')">
  <span>%s</span><span class="ctx-count">%d장 ▾</span>
</div>
<div class="ctx-section" id="%s">`, gid, ctxLabel, len(g.Photos), gid)
			} else {
				_ = gi
				photoRows += fmt.Sprintf(`<div id="%s">`, gid)
			}

			for _, p := range g.Photos {
				usedBadge := ""
				if p.Used {
					usedBadge = `<span class="badge used">포스팅됨</span>`
				} else if p.Blog {
					usedBadge = `<span class="badge ok">블로그 가능</span>`
				}
				disabledAttr := ""
				if p.Used {
					disabledAttr = "disabled"
				}
				photoRows += fmt.Sprintf(`
<div class="photo-row" data-filename="%s">
  <input type="checkbox" class="photo-check" value="%s" %s>
  <img src="/posting/img/%s" class="thumb" loading="lazy">
  <div class="photo-meta">
    <div class="photo-label">%s</div>
    <div class="photo-sub">점수 %d/10 %s</div>
  </div>
</div>`, p.Filename, p.Filename, disabledAttr, p.Filename, p.Label, p.Score, usedBadge)
			}
			photoRows += `</div>` // ctx-section
		}
		photoRows += `</div>` // date-section
	}

	// 초안 그룹화 (GroupID 기준) — DB에서 로드
	allDrafts, _ := dbListDrafts()
	type draftGroup struct {
		GroupID  string
		Title    string
		Versions []Draft
	}
	groupMap := map[string]*draftGroup{}
	var groupOrder []string
	for _, d := range allDrafts {
		if _, exists := groupMap[d.GroupID]; !exists {
			groupMap[d.GroupID] = &draftGroup{GroupID: d.GroupID, Title: d.Title}
			groupOrder = append(groupOrder, d.GroupID)
		}
		groupMap[d.GroupID].Versions = append(groupMap[d.GroupID].Versions, d)
	}
	// 각 그룹 내 버전 정렬 (버전 오름차순), 타이틀 = 최신 버전
	for _, g := range groupMap {
		sort.Slice(g.Versions, func(i, j int) bool {
			return g.Versions[i].Version < g.Versions[j].Version
		})
		g.Title = g.Versions[len(g.Versions)-1].Title
	}

	// 초안 목록 HTML
	var draftHTML string
	if len(groupOrder) == 0 {
		draftHTML = `<p class="empty">저장된 초안이 없습니다.</p>`
	}
	for _, gid := range groupOrder {
		g := groupMap[gid]
		latest := g.Versions[len(g.Versions)-1]

		// 버전 뱃지 (버튼으로 — JS loadDraft 호출)
		var versionLinks string
		for _, v := range g.Versions {
			active := ""
			if v.ID == latest.ID {
				active = " v-active"
			}
			versionLinks += fmt.Sprintf(`<button class="v-badge%s" data-id="%s" onclick="loadDraft('%s')">v%d</button>`, active, v.ID, v.ID, v.Version)
		}

		draftHTML += fmt.Sprintf(`
<div class="draft-group" id="draft-%s">
  <div class="draft-group-title" onclick="loadDraft('%s')">
    <span>%s</span>
    <button class="btn-del" onclick="event.stopPropagation();deleteDraft('%s')">삭제</button>
  </div>
  <div class="v-badges">%s</div>
</div>`, gid, latest.ID, g.Title, gid, versionLinks)
	}

	html := fmt.Sprintf(`<!DOCTYPE html>
<html lang="ko">
<head>
<meta charset="UTF-8">
<title>POSTING</title>
<style>
* { box-sizing: border-box; margin: 0; padding: 0; }
::-webkit-scrollbar { width: 4px; height: 4px; }
::-webkit-scrollbar-track { background: transparent; }
::-webkit-scrollbar-thumb { background: #2a2a2a; border-radius: 2px; }
::-webkit-scrollbar-thumb:hover { background: #444; }
body { font-family: -apple-system, sans-serif; background: #0f0f0f; color: #eee; display: flex; height: 100vh; overflow: hidden; font-size: 14px; padding-top: 56px; min-width: 960px; }

.app-nav { position: fixed; top: 0; left: 0; right: 0; height: 56px; z-index: 100; display: flex; align-items: center; gap: 8px; padding: 0 20px; background: #0f0f0f; border-bottom: 1px solid #272727; }
.nav-item { padding: 6px 14px; border-radius: 18px; font-size: 13px; font-weight: 500; text-decoration: none; color: #aaa; }
.nav-item:hover { background: #272727; color: #f1f1f1; }
.nav-active { color: #f1f1f1 !important; background: #272727 !important; }

/* 초안 목록 (왼쪽) */
.panel-drafts { width: 240px; flex-shrink: 0; background: #111; border-right: 1px solid #222; display: flex; flex-direction: column; }
.panel-drafts h2 { font-size: 14px; color: #888; padding: 16px 16px 12px; border-bottom: 1px solid #222; letter-spacing: .04em; }
.draft-list { flex: 1; overflow-y: auto; padding: 8px; }
.draft-group { margin-bottom: 6px; }
.draft-group-title { font-size: 15px; color: #ccc; font-weight: 600; padding: 10px 12px 5px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; cursor: pointer; border-radius: 6px; display: flex; justify-content: space-between; align-items: center; }
.draft-group-title:hover { background: #1a1a1a; }
.v-badges { display: flex; gap: 6px; padding: 4px 12px 10px; flex-wrap: wrap; }
.v-badge { font-size: 13px; padding: 4px 12px; border-radius: 10px; background: #1e1e1e; color: #666; cursor: pointer; border: 1px solid #2a2a2a; }
.v-badge:hover { background: #2a2a2a; color: #bbb; }
.v-badge.v-active { background: #e74c3c; color: #fff; border-color: #e74c3c; }
.btn-del { font-size: 10px; padding: 2px 6px; border-radius: 8px; background: none; border: 1px solid #2a2a2a; color: #444; cursor: pointer; flex-shrink: 0; }
.btn-del:hover { border-color: #e74c3c; color: #e74c3c; }
.empty { color: #444; padding: 24px 0; text-align: center; font-size: 13px; }

/* 미리보기 공통 */
.panel-preview { flex: 1; display: flex; flex-direction: column; overflow: hidden; background: #1e1e1e; }
.panel-panels { flex: 1; display: flex; overflow: hidden; gap: 20px; }
.panel-header { flex-shrink: 0; height: 96px; display: flex; align-items: center; gap: 14px; padding: 0 20px; background: #161616; border-bottom: 1px solid #222; }
.panel-header-title { font-size: 22px; font-weight: 700; color: #fff; flex: 1; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.panel-header-meta { font-size: 12px; color: #555; white-space: nowrap; }
.panel-header-btn { padding: 5px 12px; border-radius: 6px; border: 1px solid #333; background: #1a1a1a; color: #aaa; font-size: 12px; cursor: pointer; }
.panel-header-btn:hover { background: #2a2a2a; color: #fff; }
.preview-placeholder { display: flex; align-items: center; justify-content: center; height: 100%%; color: #333; font-size: 15px; }

/* PC 뷰 — 네이버 블로그 PC 근사 */
.panel-pc { flex: 1; min-width: 400px; overflow: auto; border-right: none; background: #1e1e1e; scrollbar-width: none; }
.panel-pc::-webkit-scrollbar { display: none; }
.panel-pc-label { display: none; }
.preview-inner { width: 100%%; margin: 0; background: #1e1e1e; padding: 24px 10px 40px; }
.preview-title { font-size: 22px; color: #fff; font-weight: 700; margin-bottom: 6px; line-height: 1.4; }
.preview-meta { font-size: 13px; color: #666; margin-bottom: 20px; padding-bottom: 16px; }
.p-photo { width: 100%%; display: block; margin-top: 30px; margin-bottom: 30px; }
.p-text { background: #1e1e1e; padding: 20px 0 24px; color: #fff; font-size: 15px; line-height: 1.9; margin-bottom: 0; }
.p-subheading { font-size: 19px; font-weight: 700; color: #fff; margin: 40px 0 0; }
.m-subheading { font-size: 17px; font-weight: 700; color: #191919; padding: 20px 16px 0; }
.p-hr { border: none; border-top: 2px solid #333; margin: 0; }
.p-photo-title { text-align: center; font-size: 13px; color: #888; padding: 6px 0 2px; }
.m-photo-title { text-align: center; font-size: 12px; color: #999; padding: 5px 16px 2px; background: #fff; }
.photo-wrap { position: relative; display: block; }
.photo-cap { position: absolute; bottom: 0; left: 0; right: 0; background: rgba(0,0,0,.5); color: #ddd; font-size: 15px; padding: 8px 12px; line-height: 1.4; backdrop-filter: blur(2px); }
.photo-score { position: absolute; bottom: 10px; right: 10px; z-index: 2; background: rgba(0,0,0,.7); color: #fff; font-size: 13px; font-weight: 700; padding: 2px 8px; border-radius: 10px; }

/* 모바일 뷰 — 네이버 블로그 모바일 근사값 */
.panel-mobile { width: 420px; flex-shrink: 0; overflow-y: auto; overflow-x: hidden; background: #1e1e1e; padding: 0; display: flex; flex-direction: column; align-items: center; scrollbar-width: none; }
.panel-mobile::-webkit-scrollbar { display: none; }
.panel-meta { width: 440px; flex-shrink: 0; overflow-y: auto; overflow-x: hidden; background: #1e1e1e; padding: 24px 10px 40px 20px; margin-right: 10px; scrollbar-width: none; }
.panel-meta::-webkit-scrollbar { display: none; }
.mobile-content-wrap { display: flex; flex-direction: column; align-items: center; width: 100%%; padding: 24px 20px 40px; }
@media (min-width: 1400px) {
  .panel-mobile { width: fit-content; flex-shrink: 0; }
  .mobile-content-wrap { flex-direction: row; align-items: flex-start; gap: 20px; padding-left: 0; padding-right: 0; }
  .mobile-frame { margin-right: 0; }
  .meta-panel { width: 418px; zoom: 1; position: sticky; top: 16px; overflow-y: auto; overflow-x: hidden; max-height: calc(100vh - 120px); }
}
.panel-mobile-label { display: none; }
.mobile-frame { width: 393px; background: #fff; border-radius: 8px; flex-shrink: 0; display: flex; flex-direction: column; }
.mobile-screen { overflow-y: visible; overflow-x: hidden; }
.mobile-screen::-webkit-scrollbar { display: none; }
.mobile-title { font-size: 18px; color: #191919; font-weight: 700; padding: 16px 16px 4px; line-height: 1.4; }
.mobile-meta { font-size: 12px; color: #999; padding: 0 16px 14px; margin-bottom: 0; }
.m-photo { width: 100%%; display: block; margin-top: 20px; }
.m-text { background: #fff; padding: 20px 16px 24px; color: #333; font-size: 16px; line-height: 1.9; margin-bottom: 0; }
.m-hr { border: none; border-top: 2px solid #ededed; margin: 0; }

/* 키워드 메타 패널 */
.meta-panel { width: 100%%; zoom: 1; margin: 0 0 40px; background: #161616; border-radius: 16px; overflow-x: hidden; border: 1px solid #2a2a2a; }
.meta-panel-header { padding: 10px 18px 8px; display: flex; align-items: center; justify-content: space-between; border-bottom: 1px solid #222; }
.meta-panel-title { font-size: 11px; font-weight: 700; color: #aaa; letter-spacing: .15em; }
.meta-section { padding: 14px 18px; }
.meta-section-label { font-size: 11px; color: #444; letter-spacing: .08em; text-transform: uppercase; margin-bottom: 8px; }
.meta-section-val { font-size: 19px; color: #fff; font-weight: 700; line-height: 1.3; }
.meta-divider { height: 1px; background: #222; margin: 0; }
.meta-loading { font-size: 13px; color: #444; padding: 4px 0; }
.kw-cards { display: flex; flex-direction: column; gap: 6px; }
.kw-card { display: flex; align-items: center; gap: 10px; padding: 0; }
.kw-card-name { font-size: 15px; color: #ccc; font-weight: 600; min-width: 0; flex: 1; }
.kw-card-stats { display: flex; gap: 8px; align-items: center; flex-shrink: 0; }
.kw-stat-val { font-size: 15px; font-weight: 700; }
.kw-divider { color: #333; font-size: 13px; }
.meta-stats-row { display: flex; gap: 28px; }
.meta-stat-item {}
.meta-stat-num { font-size: 26px; color: #fff; font-weight: 700; line-height: 1.2; }
.meta-stat-unit { font-size: 13px; color: #555; font-weight: 400; margin-left: 3px; }
.score-block { padding: 14px 18px; }
.score-row { display: flex; gap: 16px; margin-bottom: 14px; }
.score-item { flex: 1; background: #1a1a1a; border-radius: 10px; padding: 12px 14px; }
.score-label { font-size: 10px; color: #555; letter-spacing: .1em; text-transform: uppercase; margin-bottom: 6px; }
.score-num { font-size: 28px; font-weight: 700; line-height: 1; }
.score-criteria { display: flex; flex-direction: column; gap: 4px; }
.score-crit { display: flex; justify-content: space-between; align-items: center; font-size: 12px; color: #666; }
.score-crit-label { flex: 1; }
.score-crit-val { font-size: 11px; font-weight: 600; }
.crit-pass { color: #4ade80; }
.crit-fail { color: #444; }
.hist-list { display: flex; flex-direction: column; gap: 4px; margin-top: 6px; }
.hist-item { display: flex; justify-content: space-between; align-items: center; padding: 8px 0; border-bottom: 1px solid #222; text-decoration: none; cursor: pointer; }
.hist-item:last-child { border-bottom: none; }
.hist-title { font-size: 12px; color: #aaa; flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; padding-right: 10px; }
.hist-item:hover .hist-title { color: #fff; }
.hist-days { font-size: 11px; color: #555; flex-shrink: 0; }
.freq-wrap { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 8px; }
.freq-item { display: flex; align-items: center; gap: 4px; background: #222; border-radius: 8px; padding: 3px 8px; }
.freq-word { font-size: 12px; color: #ccc; }
.freq-cnt { font-size: 12px; font-weight: 700; color: #e74c3c; }


</style>
</head>
<body>

<nav class="app-nav">
  <!-- PHOTO 앱 리포트 URL: 환경에 맞게 수정 -->
  <a href="#" class="nav-item" id="nav-photo">📷 PHOTO</a>
  <span class="nav-item nav-active">✍️ POSTING</span>
</nav>

<div class="panel-drafts">
  <h2>✍️ POSTING DRAFTS</h2>
  <div class="draft-list" id="draft-list">%s</div>
</div>

<div class="panel-preview" id="panel-preview">
  <div class="panel-header" id="panel-header"><span class="panel-header-title" style="color:#444">← 초안을 선택하세요</span></div>
  <div class="panel-panels">
    <div class="panel-pc" id="panel-pc"></div>
    <div class="panel-mobile" id="panel-mobile"></div>
    <div class="panel-meta" id="panel-meta"></div>
  </div>
</div>


<script>
const es = new EventSource('/posting/events');
es.onmessage = e => {
  if (e.data !== 'reload') return;
  if (currentDraftId) {
    const pc = document.getElementById('panel-pc');
    const mob = document.getElementById('panel-mobile');
    const meta = document.getElementById('panel-meta');
    const scrolls = [pc?.scrollTop||0, mob?.scrollTop||0, meta?.scrollTop||0];
    loadDraft(currentDraftId).then(() => {
      if (pc) pc.scrollTop = scrolls[0];
      if (mob) mob.scrollTop = scrolls[1];
      if (meta) meta.scrollTop = scrolls[2];
    });
  } else { location.reload(); }
};

let currentDraftId = null;
async function loadDraft(id) {
  currentDraftId = id;
  document.querySelectorAll('.v-badge').forEach(b => {
    b.classList.toggle('v-active', b.dataset.id === id);
  });
  const res = await fetch('/posting/draft/' + id + '?fmt=json');
  const d = await res.json();
  const sections = d.body.split('\n---\n').map(s => s.trim()).filter(Boolean);
  const maxLen = Math.max(d.photos.length, sections.length);

  // 사진 메타 일괄 조회
  let metaMap = {};
  if (d.photos.length > 0) {
    const mr = await fetch('/posting/photo-meta?files=' + d.photos.join(','));
    const mArr = await mr.json();
    mArr.forEach(m => { metaMap[m.file] = m; });
  }

  function photoCaption(file) {
    const m = metaMap[file] || {};
    const dsc = file.replace(/\.[^.]+$/, '');
    const date = (m.date || '').slice(0, 10).replace(/-/g, '');
    const label = m.label || '';
    return [dsc, date, label].filter(Boolean).join(' · ');
  }

  // 상단 헤더 업데이트
  document.getElementById('panel-header').innerHTML =
    '<span class="panel-header-title">' + d.title + '</span>' +
    '<button class="panel-header-btn" onclick="exportPhotos()">사진 내보내기</button>' +
    '<button class="panel-header-btn" onclick="exportBody()">본문 내보내기</button>';

  // PC 뷰
  let pHTML = '<div class="panel-pc-label">💻 PC</div><div class="preview-inner">';

  for (let i = 0; i < maxLen; i++) {
    let subH = '', dscTitle = '', secBody = '';
    if (i < sections.length) {
      let sec = sections[i];
      if (!sec.startsWith('[DSC')) {
        const fnl = sec.indexOf('\n\n');
        if (fnl >= 0) { subH = sec.slice(0, fnl); sec = sec.slice(fnl+2); }
        else { subH = sec; sec = ''; }
      }
      const dm = sec.match(/^\[DSC\d+\]\s*(.+?)(\n|$)/);
      if (dm) { dscTitle = dm[1].trim(); secBody = sec.replace(/^\[DSC\d+\][^\n]*\n?/, '').trim(); }
      else secBody = sec.trim();
    }
    if (subH) pHTML += '<div class="p-subheading">' + subH + '</div>';
    if (i < d.photos.length) {
      const m = metaMap[d.photos[i]] || {};
      pHTML += '<div class="photo-wrap"><img class="p-photo" style="' + (i===0&&!subH?'margin-top:0':'') + '" src="/posting/img/' + d.photos[i] + '">';
      pHTML += '<div class="photo-cap">' + photoCaption(d.photos[i]) + '</div>';
      if (m.score) { const s=m.score; const sc=s>=9?'#4ade80':s>=8?'#fbbf24':'#fff'; pHTML += '<div class="photo-score" style="color:'+sc+'">' + s + '/10</div>'; }
      pHTML += '</div>';
    }
    if (dscTitle) pHTML += '<div class="p-photo-title">' + dscTitle + '</div>';
    if (secBody) pHTML += '<div class="p-text">' + secBody.replace(/\n/g, '<br>') + '</div>';
  }
  pHTML += '</div>';
  document.getElementById('panel-pc').innerHTML = pHTML;

  // 모바일 뷰
  let mHTML = '<div class="mobile-content-wrap"><div class="mobile-frame"><div class="mobile-screen">';
  mHTML += '<div class="mobile-title">' + d.title + '</div>';
  mHTML += '<div class="mobile-meta">' + d.created_at + ' · 사진 ' + d.photos.length + '장</div>';
  for (let i = 0; i < maxLen; i++) {
    let mSubH = '', mDscTitle = '', mSecBody = '';
    if (i < sections.length) {
      let sec = sections[i];
      if (!sec.startsWith('[DSC')) {
        const fnl = sec.indexOf('\n\n');
        if (fnl >= 0) { mSubH = sec.slice(0, fnl); sec = sec.slice(fnl+2); }
        else { mSubH = sec; sec = ''; }
      }
      const dm = sec.match(/^\[DSC\d+\]\s*(.+?)(\n|$)/);
      if (dm) { mDscTitle = dm[1].trim(); mSecBody = sec.replace(/^\[DSC\d+\][^\n]*\n?/, '').trim(); }
      else mSecBody = sec.trim();
    }
    if (mSubH) mHTML += '<div class="m-subheading">' + mSubH + '</div>';
    if (i < d.photos.length) {
      mHTML += '<img class="m-photo" style="' + (i===0&&!mSubH?'margin-top:0':'') + '" src="/posting/img/' + d.photos[i] + '">';
    }
    if (mDscTitle) mHTML += '<div class="m-photo-title">' + mDscTitle + '</div>';
    if (mSecBody) mHTML += '<div class="m-text">' + mSecBody.replace(/\n/g, '<br>') + '</div>';
  }
  mHTML += '</div></div>';
  // 키워드 메타 패널 (mobile-content-wrap 안에 포함 — 닫기는 infoHTML 뒤에)
  const keywords = (d.tags || '').match(/#([^\s#]+)/g) || [];
  // EXCLUDE_TAG: 태그 목록에서 제외할 브랜드/기관명 (환경에 맞게 수정)
  const excludeTag = ''; // 예: '내브랜드명'
  const kwList = keywords.map(k => k.replace('#', '')).filter(k => !excludeTag || k !== excludeTag);
  // SEO 점수 계산
  const bodyText = d.body.replace(/\[DSC\d+\]/g, '').replace(/\n---\n/g, ' ');
  const mainKw = kwList[0] || '';
  const kwCount = mainKw ? (bodyText.match(new RegExp(mainKw, 'g')) || []).length : 0;
  const charCnt = bodyText.replace(/\n/g, '').trim().length;
  const photoCount = d.photos.length;
  const tagCount = (d.tags || '').match(/#[^\s#]+/g)?.length || 0;
  const titleLen = d.title.length;

  // 공통 분석값
  const hasKoreanFilename = d.photos.some(p => /[가-힣]/.test(p));
  const hasQuestion = /나요|까요|일까|ㄹ까|\?/.test(bodyText);
  const hasCTA = /문의|상담|연락|www\.|배우고 싶다면|시작이 여기/.test(bodyText);
  const kwInTitle = mainKw && d.title.includes(mainKw);
  const kwInTag = mainKw && (d.tags||'').includes(mainKw);
  const kwConsistent = kwInTitle && kwInTag && kwCount >= 2;
  const numCount = (bodyText.match(/\d+/g) || []).length;
  const stepWords = ['먼저','다음','마지막','단계','순서','이후','완료','진행','시작','마무리','준비','제거','도포','분사','연마','부착','적용','확인','세척'];
  const stepCount = stepWords.filter(w => bodyText.includes(w)).length;
  const techWords = ['폴리카보네이트','UV','코팅','사포','복원액','마스킹','경화','황변','투과율','열화','산화','마이크로파이버','컴파운드','폴리셔','세라믹','도막','클리어','버프'];
  const techCount = techWords.filter(w => bodyText.includes(w)).length;
  const sentences = bodyText.split(/[.。!?]\s/).filter(s => s.trim().length > 10);
  const avgLen = sentences.length > 0 ? Math.round(sentences.reduce((a,s) => a + s.length, 0) / sentences.length) : 0;
  // 신뢰 표현: 기관명/브랜드명을 아래 정규식에 추가하세요
  const hasTrust = /학원|강사|전문가|업체/.test(bodyText);
  const hasBeforeAfter = /(전|이전|작업 전|복원 전).{0,30}(후|이후|작업 후|복원 후)/.test(bodyText);
  const hasQA = hasQuestion && stepCount >= 2;
  const estimatedReadMin = Math.round((charCnt / 500) + (photoCount * 0.1));
  const goodReadTime = estimatedReadMin >= 3;
  const hasImageTextMix = photoCount >= 10 && charCnt >= 1000;

  // 공통 분석값 추가
  const hasOriginalPhoto = d.photos.some(p => /DSC\d+/i.test(p));
  const kwSectionCount = sections.filter(s => mainKw && s.includes(mainKw)).length;
  const kwDistributed = kwSectionCount >= 3;
  const noSpam = !/구매|무료|할인|이벤트|특가|클릭|공유/.test(bodyText);
  const kwNotOverused = kwCount >= 2 && kwCount <= 10;

  // 알고리즘별 체크리스트
  const algoSections = [
    {
      name: 'C-Rank', desc: '계정 신뢰도',
      items: [
        { label: '키워드 제목 포함', pass: kwInTitle, detail: kwInTitle ? '있음' : '없음' },
        { label: '키워드 태그 포함', pass: kwInTag, detail: kwInTag ? '있음' : '없음' },
        { label: '키워드 본문 적정 반복 (2~10회)', pass: kwNotOverused, detail: kwCount + '회' },
        { label: '해시태그 2개↑', pass: tagCount >= 2, detail: tagCount + '개' },
        { label: '제목 15자 이내', pass: titleLen <= 15, detail: titleLen + '자' },
        { label: '광고성 문구 없음', pass: noSpam, detail: noSpam ? '양호' : '과잉' },
        { label: '주제 일관성 (사진+텍스트)', pass: hasImageTextMix, detail: hasImageTextMix ? '적합' : '부족' },
        { label: '정보 출처 신뢰 표시', pass: hasTrust, detail: hasTrust ? '있음' : '없음' },
        { label: 'CTA 포함 (문의·연락 유도)', pass: hasCTA, detail: hasCTA ? '있음' : '없음' },
      ]
    },
    {
      name: 'D.I.A.+', desc: '포스팅 품질',
      items: [
        { label: '글자수 2000~3000자', pass: charCnt >= 2000 && charCnt <= 3000, detail: charCnt.toLocaleString() + '자' },
        { label: '전문용어 3개↑', pass: techCount >= 3, detail: techCount + '개' },
        { label: '구체적 수치 3개↑', pass: numCount >= 3, detail: numCount + '개' },
        { label: '단락 구조화 10개↑', pass: sections.length >= 10, detail: sections.length + '개' },
        { label: '사진 14~25장', pass: photoCount >= 14 && photoCount <= 25, detail: photoCount + '장' },
        { label: '원본 사진 포함 (DSC)', pass: hasOriginalPhoto, detail: hasOriginalPhoto ? '있음' : '없음' },
        { label: '키워드 여러 섹션 분포 (3↑)', pass: kwDistributed, detail: kwSectionCount + '개 섹션' },
      ]
    },
    {
      name: 'VIEW 탭', desc: '사용자 반응 신호',
      items: [
        { label: '예상 체류 3분↑', pass: goodReadTime, detail: estimatedReadMin + '분' },
        { label: '제목 클릭 유인 (질문형·수치)', pass: hasQuestion || numCount >= 5, detail: (hasQuestion ? '질문형' : '') + (numCount >= 5 ? ' 수치' + numCount + '개' : '') || '없음' },
        { label: '전/후 비교 결과 (공감 유도)', pass: hasBeforeAfter, detail: hasBeforeAfter ? '있음' : '없음' },
        { label: '정보 밀도 충분 (저장 유도)', pass: charCnt >= 2000 && techCount >= 3, detail: charCnt.toLocaleString() + '자·전문어' + techCount + '개' },
      ]
    },
    {
      name: '큐: (Naver AI)', desc: 'GEO · 네이버 AI 인용',
      items: [
        { label: '구체적 수치 5개↑', pass: numCount >= 5, detail: numCount + '개' },
        { label: '단계 표현 3개↑', pass: stepCount >= 3, detail: stepCount + '개' },
        { label: '전문용어 3개↑', pass: techCount >= 3, detail: techCount + '개' },
        { label: '평균 문장 20자↑', pass: avgLen >= 20, detail: avgLen + '자' },
        { label: '신뢰 정보 (학원·강사)', pass: hasTrust, detail: hasTrust ? '있음' : '없음' },
        { label: '전/후 비교 설명', pass: hasBeforeAfter, detail: hasBeforeAfter ? '있음' : '없음' },
        { label: '질문-답변 구조', pass: hasQA, detail: hasQA ? '있음' : '없음' },
      ]
    },
    {
      name: 'GEO (챗GPT·Claude)', desc: 'AI 인용 최적화',
      items: [
        // 기관명/브랜드명을 아래 정규식에 추가하세요
        { label: '기관명 명시 (출처 신뢰)', pass: /학원|업체|전문/.test(bodyText), detail: /학원|업체|전문/.test(bodyText) ? '있음' : '없음' },
        { label: '1인칭 경험·현장 사진', pass: hasTrust && photoCount > 0, detail: hasTrust && photoCount > 0 ? '있음' : '없음' },
        { label: '인용 가능 수치 5개↑', pass: numCount >= 5, detail: numCount + '개' },
        { label: '질문→직접 답변 구조', pass: hasQA, detail: hasQA ? '있음' : '없음' },
        { label: '단계형 구조 3개↑', pass: stepCount >= 3, detail: stepCount + '개' },
        { label: '주제 완결성 (2000자↑·10단락↑)', pass: charCnt >= 2000 && sections.length >= 10, detail: charCnt.toLocaleString() + '자·' + sections.length + '단락' },
      ]
    },
    {
      name: '인간적인 부분', desc: '감성 서술 · 공감',
      items: [
        { label: '현장 인물 등장 (수강생·강사)', pass: /수강생|강사|학생/.test(bodyText), detail: /수강생|강사|학생/.test(bodyText) ? '있음' : '없음' },
        { label: '감정·반응 묘사', pass: /표정|느낌|달라지|뿌듯|집중|몰입/.test(bodyText), detail: /표정|느낌|달라지|뿌듯|집중|몰입/.test(bodyText) ? '있음' : '없음' },
        { label: '독자 공감 유도 (직접·경험)', pass: /직접|해봐야|느껴봐야|경험/.test(bodyText), detail: /직접|해봐야|느껴봐야|경험/.test(bodyText) ? '있음' : '없음' },
        { label: '이야기 완결 (전→과정→결과)', pass: hasBeforeAfter && hasCTA, detail: hasBeforeAfter && hasCTA ? '있음' : '부분' },
        { label: '감각 디테일 (촉각·시각 묘사)', pass: /손가락|눈으로|뿌옇|투명|선명/.test(bodyText), detail: /손가락|눈으로|뿌옇|투명|선명/.test(bodyText) ? '있음' : '없음' },
      ]
    }
  ];

  const allSeoItems = [...algoSections[0].items, ...algoSections[1].items, ...algoSections[2].items];
  const geoItems2 = algoSections[3].items;
  const seoScore = Math.round(allSeoItems.filter(i => i.pass).length / allSeoItems.length * 100);
  const geoScore = Math.round(geoItems2.filter(i => i.pass).length / geoItems2.length * 100);
  const seoColor = seoScore >= 80 ? '#4ade80' : seoScore >= 60 ? '#fbbf24' : '#f87171';
  const geoColor = geoScore >= 80 ? '#4ade80' : geoScore >= 60 ? '#fbbf24' : '#f87171';

  function criHTML(items) {
    return items.map(i => '<div class="score-crit"><span class="score-crit-label">' + i.label + '</span><span class="score-crit-val ' + (i.pass ? 'crit-pass' : 'crit-fail') + '">' + (i.pass ? '✓ ' : '✗ ') + i.detail + '</span></div>').join('');
  }

  let infoHTML = '<div class="meta-panel">';
  infoHTML += '<div class="meta-panel-header"><span class="meta-panel-title">POST META</span></div>';
  infoHTML += '<div class="score-block">';
  infoHTML += '<div class="score-row">';
  infoHTML += '<div class="score-item"><div class="score-label">SEO</div><div class="score-num" style="color:' + seoColor + '">' + seoScore + '</div></div>';
  infoHTML += '<div class="score-item"><div class="score-label">GEO</div><div class="score-num" style="color:' + geoColor + '">' + geoScore + '</div></div>';
  infoHTML += '</div>';
  algoSections.forEach(sec => {
    const passCount = sec.items.filter(i => i.pass).length;
    const secColor = passCount === sec.items.length ? '#4ade80' : passCount >= sec.items.length * 0.6 ? '#fbbf24' : '#f87171';
    infoHTML += '<div style="margin-top:12px"><div style="font-size:11px;color:#555;letter-spacing:.08em;margin-bottom:6px;display:flex;justify-content:space-between"><span>' + sec.name + ' <span style="color:#333">' + sec.desc + '</span></span><span style="color:' + secColor + '">' + passCount + '/' + sec.items.length + '</span></div>';
    infoHTML += '<div class="score-criteria">' + criHTML(sec.items) + '</div></div>';
  });
  infoHTML += '</div>';
  infoHTML += '<div class="meta-divider"></div>';

  // ── 사용자 설정 ──
  const hasLicensePlate = (d.tags||'').includes('#번호판가림필요');
  const hasEmoji = /[\u{1F300}-\u{1FFFF}\u{2600}-\u{27BF}]/u.test(bodyText);
  const allSecHasDSC = d.body.split('\n---\n').every(s => /\[DSC\d+\]/.test(s.trim()));
  // 단어 빈도 미리 계산 (10회 초과 단어 체크용) — 타이틀/태그 키워드는 제외
  const _stopWords = new Set(['이','그','저','을','를','이','가','은','는','에','의','로','으로','에서','도','와','과','하고','하는','합니다','있어','있는','있습니다','등','수','후','전','때','같은','더','또','및','위한','통해','위해','해서','해야','하면','하지','됩니다','되어','되는','않는','않아','않습니다','DSC','www']);
  const _ptcls = ['으로서','에서부터','으로부터','이라고','이라는','이라면','이라도','으로는','으로도','에서도','에서는','에게서','에서','에게','이다','이고','이나','이라','이면','이야','으로','보다','처럼','만큼','라고','라는','라면','라도','한테','마저','조차','부터','까지','은','는','이','가','을','를','의','에','로','와','과','도','만'];
  function _strip(w){for(const p of _ptcls){if(w.length>p.length+1&&w.endsWith(p))return w.slice(0,w.length-p.length);}return w;}
  // 타이틀+태그에서 키워드 추출 → 제외 목록
  const _titleKws = new Set();
  (d.title||'').split(/[\s　]+/).forEach(w => { w=_strip(w.trim()); if(w.length>=2) _titleKws.add(w); });
  (d.tags||'').replace(/#/g,' ').split(/[\s　]+/).forEach(w => { w=_strip(w.trim()); if(w.length>=2) _titleKws.add(w); });
  const _cleanBody = d.body.replace(/\[DSC\d+\]/g, '').replace(/\n---\n/g, ' ').replace(/[^\uAC00-\uD7A3a-zA-Z0-9\s]/g, ' ');
  const _wf = {};
  _cleanBody.split(/\s+/).forEach(w => { w=_strip(w.trim()); if(w.length<2||_stopWords.has(w)||_titleKws.has(w))return; _wf[w]=(_wf[w]||0)+1; });
  // 단방향 접두어 병합 (타이틀 키워드 포함 복합어도 제외)
  const _stemList = Object.keys(_wf).sort((a,b)=>a.length-b.length);
  const _merged = Object.assign({}, _wf);
  _stemList.forEach(sh => { if(sh.length<3)return; _stemList.forEach(lg => { if(lg!==sh&&lg.startsWith(sh)&&lg.length>=sh.length+2){_merged[sh]=(_merged[sh]||0)+(_wf[lg]||0);} }); });
  const overusedWords = Object.entries(_merged).filter(([,c]) => c >= 10).map(([w,c]) => w+'('+c+')');
  const noOverused = overusedWords.length === 0;
  const autoChecks = [
    { label: '이모지 없음', pass: !hasEmoji, detail: hasEmoji ? '발견됨' : '없음' },
    { label: 'DSC 파일번호 전 섹션 표시', pass: allSecHasDSC, detail: allSecHasDSC ? '전체 표시' : '누락 있음' },
    { label: '번호판 노출 없음', pass: !hasLicensePlate, detail: hasLicensePlate ? '가림 필요' : '없음', warn: hasLicensePlate },
    { label: '단어 10회 미만 사용', pass: noOverused, detail: noOverused ? '양호' : overusedWords.join(', ') },
  ];
  const manualKeys = ['photo-order', 'plate-done', 'upload-done'];
  const manualLabels = ['사진 순서 최종 확인', '번호판 가림 처리 완료', '네이버 업로드 완료'];
  const sysKey = 'syschk-' + d.id;
  const saved = JSON.parse(localStorage.getItem(sysKey) || '{}');

  infoHTML += '<div class="meta-section">';
  infoHTML += '<div class="meta-section-label">사용자 설정</div>';
  autoChecks.forEach(c => {
    const color = c.warn ? '#fbbf24' : (c.pass ? '#4ade80' : '#f87171');
    infoHTML += '<div class="score-crit"><span class="score-crit-label">' + c.label + '</span><span class="score-crit-val" style="color:' + color + '">' + (c.pass ? '✓ ' : '✗ ') + c.detail + '</span></div>';
  });
  manualKeys.forEach((k, i) => {
    const checked = !!saved[k];
    infoHTML += '<div class="score-crit" style="cursor:pointer" onclick="toggleSysChk(\'' + sysKey + '\',\'' + k + '\')">' +
      '<span class="score-crit-label">' + manualLabels[i] + '</span>' +
      '<span class="score-crit-val" style="color:' + (checked ? '#4ade80' : '#444') + '">' + (checked ? '✓ 완료' : '○ 미완') + '</span></div>';
  });
  infoHTML += '</div>';
  infoHTML += '<div class="meta-divider"></div>';
  infoHTML += '<div class="meta-section">';
  infoHTML += '<div class="meta-section-label">키워드 분석</div>';
  infoHTML += '<div id="meta-kw"><div class="meta-loading">조회 중...</div></div>';
  infoHTML += '</div>';
  infoHTML += '<div class="meta-divider"></div>';
  infoHTML += '<div class="meta-section"><div class="meta-section-label">단어 빈도</div><div class="freq-wrap" id="word-freq"></div></div>';
  infoHTML += '<div class="meta-divider"></div>';
  infoHTML += '<div class="meta-section meta-stats-row">';
  const charCount = d.body.replace(/\n---\n/g, '').replace(/\n/g, '').length;
  infoHTML += '<div class="meta-stat-item"><div class="meta-section-label">사진</div><div class="meta-stat-num">' + d.photos.length + '<span class="meta-stat-unit">장</span></div></div>';
  infoHTML += '<div class="meta-stat-item"><div class="meta-section-label">글자 수</div><div class="meta-stat-num" id="char-count">-<span class="meta-stat-unit">자</span></div><div style="font-size:10px;color:#444;margin-top:2px" id="char-count-nospace"></div></div>';
  infoHTML += '</div>';
  infoHTML += '</div>';
  mHTML += '</div>'; // mobile-content-wrap 닫기

  document.getElementById('panel-mobile').innerHTML = mHTML;
  document.getElementById('panel-meta').innerHTML = infoHTML;

  // 글자 수 계산
  const charCountEl = document.getElementById('char-count');
  if (charCountEl) {
    const cleaned = d.body.replace(/\[DSC\d+\]/g, '').replace(/\n---\n/g, '').replace(/\n/g, '').trim();
    const cnt = cleaned.length;
    const cntNoSpace = cleaned.replace(/ /g, '').length;
    charCountEl.innerHTML = cnt.toLocaleString() + '<span class="meta-stat-unit">자</span>';
    const nsEl = document.getElementById('char-count-nospace');
    if (nsEl) nsEl.textContent = '공백제외 ' + cntNoSpace.toLocaleString() + '자';
  }

  // 단어 빈도 분석 — 조사 제거 + 접두어 병합
  const stopWords = new Set(['이','그','저','을','를','이','가','은','는','에','의','로','으로','에서','도','와','과','하고','하는','합니다','있어','있는','있습니다','등','이게','이렇게','그렇게','때','같은','같이','더','또','및','위한','통해','위해','대한','해서','해야','하면','하지','하여','됩니다','되어','되는','않는','않아','않습니다','수','후','전','때문','많이','모두','이미','가장','정말','이런','저런','그런','때문에','그리고','하지만','그러나','따라서','또한','바로','이후','이전','현재','이렇게','저렇게','그렇게','이번','이제','정도','아주','매우','조금','약간','한번','다시','함께','부터','까지','만약','만일','오늘','내일','어제','우리','여기','저기','거기','이곳','저곳','그곳','무엇','어떤','어떻게','얼마나','언제','누구','어느','모든','각','각각','여러','다양한','실제','정말로','먼저','나중에','마지막으로','특히','주로','대부분','거의','딱','딱히','그냥','그래서','그런데','근데','근거','따라','따른','에도','에는','에서는','에서도','하면서','하면서도','이며','이고','이나','이라','이라고','이라는','이라면','이라도','이라서','이고도','에게','에게서','에서부터','까지도','만큼','처럼','보다','라고','라는','라면','라도','라서','DSC','www','kca','com','http','https']);
  const ptcls = ['으로서','에서부터','으로부터','이라고','이라는','이라면','이라도','으로는','으로도','에서도','에서는','에게서','에서','에게','이다','이고','이나','이라','이면','이야','으로','보다','처럼','만큼','라고','라는','라면','라도','한테','마저','조차','부터','까지','은','는','이','가','을','를','의','에','로','와','과','도','만'];
  function stripP(w){for(const p of ptcls){if(w.length>p.length+1&&w.endsWith(p))return w.slice(0,w.length-p.length);}return w;}
  const cleanBody = d.body.replace(/\[DSC\d+\]/g, '').replace(/\n---\n/g, ' ').replace(/[^\uAC00-\uD7A3a-zA-Z0-9\s]/g, ' ');
  const wordFreq = {};
  cleanBody.split(/\s+/).forEach(w => {
    w = stripP(w.trim());
    if (w.length < 2 || stopWords.has(w)) return;
    wordFreq[w] = (wordFreq[w] || 0) + 1;
  });
  // 접두어 병합
  const stemList = Object.keys(wordFreq).sort((a,b)=>a.length-b.length);
  const mergedFreq = Object.assign({}, wordFreq);
  stemList.forEach(sh => { if(sh.length<3)return; stemList.forEach(lg => { if(lg!==sh&&lg.startsWith(sh)&&lg.length>=sh.length+2){mergedFreq[sh]=(mergedFreq[sh]||0)+(wordFreq[lg]||0);} }); });
  const topWords = Object.entries(mergedFreq).filter(([,c]) => c >= 2).sort((a,b) => b[1]-a[1]).slice(0, 10);

  const freqEl = document.getElementById('word-freq');
  if (freqEl && topWords.length > 0) {
    freqEl.innerHTML = topWords.map(([w,c]) => '<span class="freq-item"><span class="freq-word">' + w + '</span><span class="freq-cnt">' + c + '</span></span>').join('');
  }

  // 키워드 볼륨 + 순위 조회 (프록시 경유)
  if (kwList.length > 0) {
    const q = kwList.join(',');
    try {
      const [volRes, rankRes] = await Promise.all([
        fetch('/posting/kw-volume?q=' + encodeURIComponent(q)),
        fetch('/posting/kw-rank?q=' + encodeURIComponent(q))
      ]);
      const volData = await volRes.json();
      const rankData = await rankRes.json();
      const volMap = {};
      volData.forEach(v => { volMap[v.keyword] = v.volume; });
      const rankMap = {};
      rankData.forEach(r => { rankMap[r.keyword] = r.rank; });

      function volColor(v) {
        if (v >= 1000) return '#e74c3c';
        if (v >= 100)  return '#e67e22';
        if (v >= 10)   return '#f1c40f';
        return '#555';
      }
      function rankText(r) {
        if (!r || r === 0) return { text: '미노출', color: '#444' };
        if (r <= 3)  return { text: r + '위', color: '#2ecc71' };
        if (r <= 10) return { text: r + '위', color: '#3498db' };
        return { text: r + '위', color: '#888' };
      }

      let kwHTML = '<div class="kw-cards">';
      kwList.forEach(kw => {
        const vol = volMap[kw] || 0;
        const rk = rankText(rankMap[kw]);
        kwHTML += '<div class="kw-card">';
        kwHTML += '<span class="kw-card-name">' + kw + '</span>';
        kwHTML += '<span class="kw-card-stats">';
        kwHTML += '<span class="kw-stat-val" style="color:' + volColor(vol) + '">' + vol.toLocaleString() + '</span>';
        kwHTML += '<span class="kw-divider">·</span>';
        kwHTML += '<span class="kw-stat-val" style="color:' + rk.color + '">' + rk.text + '</span>';
        kwHTML += '</span></div>';
      });
      kwHTML += '</div>';
      document.getElementById('meta-kw').innerHTML = kwHTML;

      // 과거 글 검색
      const histRes = await fetch('/posting/kw-history?q=' + encodeURIComponent(q));
      const histData = await histRes.json();
      let hHTML = '<div class="meta-divider"></div><div class="meta-section"><div class="meta-section-label">관련 과거 글</div>';
      if (histData && histData.length > 0) {
        const h = histData[0];
        const days = h.days_ago >= 0 ? h.days_ago + '일 전' : '날짜 미상';
        const link = h.url ? ' href="' + h.url + '" target="_blank"' : '';
        hHTML += '<a class="hist-item"' + link + '><span class="hist-title">' + h.title + '</span><span class="hist-days">' + days + '</span></a>';
      } else {
        hHTML += '<div class="meta-loading">없음</div>';
      }
      hHTML += '</div>';
      document.querySelector('.meta-panel').insertAdjacentHTML('beforeend', hHTML);
    } catch(e) {
      document.getElementById('meta-kw').innerHTML = '<div class="meta-loading">검색량 API 오류</div>';
    }
  }

}

function deleteDraft(groupId) {
  if (!confirm('이 주제의 모든 버전을 삭제할까요?')) return;
  fetch('/posting/draft-group/' + groupId, { method: 'DELETE' }).then(() => location.reload());
}

function toggleSysChk(sysKey, field) {
  const saved = JSON.parse(localStorage.getItem(sysKey) || '{}');
  saved[field] = !saved[field];
  localStorage.setItem(sysKey, JSON.stringify(saved));
  if (currentDraftId) loadDraft(currentDraftId);
}

async function exportPhotos() {
  if (!currentDraftId) return;
  const res = await fetch('/posting/export/photos/' + currentDraftId, { method: 'POST' });
  if (!res.ok) { alert('사진 내보내기 실패'); return; }
  const data = await res.json();
  alert('데스크탑 "' + data.folder + '" (' + data.copied + '장) 저장됨');
}

async function exportBody() {
  if (!currentDraftId) return;
  const res = await fetch('/posting/export/body/' + currentDraftId, { method: 'POST' });
  if (!res.ok) { alert('본문 내보내기 실패'); return; }
  const data = await res.json();
  alert('데스크탑 "' + data.filename + '" 저장됨');
}

const firstBadge = document.querySelector('.v-badge.v-active');
if (firstBadge) loadDraft(firstBadge.dataset.id);
</script>
</body>
</html>`, draftHTML)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, html)
}
