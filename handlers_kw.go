package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

type kwCacheEntry struct {
	body      []byte
	expiresAt time.Time
}

// 키워드 API 캐시 (24시간)
var kwCache = struct {
	sync.Mutex
	data map[string]kwCacheEntry
}{data: map[string]kwCacheEntry{}}

func kwCacheGet(key string) ([]byte, bool) {
	kwCache.Lock()
	defer kwCache.Unlock()
	e, ok := kwCache.data[key]
	if !ok || time.Now().After(e.expiresAt) {
		return nil, false
	}
	return e.body, true
}

func kwCacheSet(key string, body []byte) {
	kwCache.Lock()
	defer kwCache.Unlock()
	kwCache.data[key] = kwCacheEntry{body: body, expiresAt: time.Now().Add(24 * time.Hour)}
}

// handleKwVolume — GET /posting/kw-volume?q=키워드1,키워드2
// 키워드 검색량 조회 (외부 서비스 프록시, 24h 캐시)
// KW_API_URL 환경변수로 키워드 API 서버 주소 설정 (기본: http://localhost:7751)
func handleKwVolume(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	key := "vol:" + q
	if cached, ok := kwCacheGet(key); ok {
		w.Header().Set("Content-Type", "application/json")
		w.Write(cached)
		return
	}
	apiBase := os.Getenv("KW_API_URL")
	if apiBase == "" {
		apiBase = "http://localhost:7751"
	}
	resp, err := http.Get(apiBase + "/volume/query?q=" + url.QueryEscape(q))
	if err != nil {
		http.Error(w, "volume API 오류", 502)
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	kwCacheSet(key, body)
	w.Header().Set("Content-Type", "application/json")
	w.Write(body)
}

// handleKwRank — GET /posting/kw-rank?q=키워드1,키워드2
// 키워드 순위 조회 (외부 서비스 프록시, 24h 캐시)
func handleKwRank(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	key := "rank:" + q
	if cached, ok := kwCacheGet(key); ok {
		w.Header().Set("Content-Type", "application/json")
		w.Write(cached)
		return
	}
	apiBase := os.Getenv("KW_API_URL")
	if apiBase == "" {
		apiBase = "http://localhost:7751"
	}
	resp, err := http.Get(apiBase + "/rank/check?q=" + url.QueryEscape(q))
	if err != nil {
		http.Error(w, "rank API 오류", 502)
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	kwCacheSet(key, body)
	w.Header().Set("Content-Type", "application/json")
	w.Write(body)
}

// handleKwHistory — GET /posting/kw-history?q=kw1,kw2
// Notion DB에서 과거 블로그 포스팅 이력을 키워드 매칭으로 검색
// 환경변수: NOTION_API_TOKEN, NOTION_CONTENT_DB_ID
func handleKwHistory(w http.ResponseWriter, r *http.Request) {
	kwRaw := r.URL.Query().Get("q")
	key := "hist:" + kwRaw
	if cached, ok := kwCacheGet(key); ok {
		w.Header().Set("Content-Type", "application/json")
		w.Write(cached)
		return
	}
	kws := strings.Split(kwRaw, ",")

	notionToken := os.Getenv("NOTION_API_TOKEN")
	if notionToken == "" {
		// .env 파일에서 로드
		envPath := os.Getenv("ENV_FILE_PATH")
		if envPath == "" {
			envPath = ".env"
		}
		if data, err := os.ReadFile(envPath); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if strings.HasPrefix(line, "NOTION_API_TOKEN=") {
					notionToken = strings.TrimPrefix(line, "NOTION_API_TOKEN=")
					notionToken = strings.TrimSpace(notionToken)
				}
			}
		}
	}

	dbID := os.Getenv("NOTION_CONTENT_DB_ID")
	if dbID == "" {
		dbID = "YOUR_NOTION_DB_ID" // Notion 콘텐츠 DB ID 설정 필요
	}
	reqBody := `{"filter":{"property":"채널","multi_select":{"contains":"블로그"}},"page_size":100}`
	req, _ := http.NewRequest("POST", "https://api.notion.com/v1/databases/"+dbID+"/query",
		strings.NewReader(reqBody))
	req.Header.Set("Authorization", "Bearer "+notionToken)
	req.Header.Set("Notion-Version", "2022-06-28")
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		http.Error(w, "Notion API 오류", 502)
		return
	}
	defer resp.Body.Close()

	var notionResp struct {
		Results []struct {
			Properties struct {
				Title struct {
					Title []struct {
						PlainText string `json:"plain_text"`
					} `json:"title"`
				} `json:"내용"`
				Date struct {
					Date *struct {
						Start string `json:"start"`
					} `json:"date"`
				} `json:"발행일"`
				URL struct {
					URL string `json:"url"`
				} `json:"URL"`
			} `json:"properties"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&notionResp); err != nil {
		http.Error(w, "Notion 파싱 오류", 500)
		return
	}

	type HistoryItem struct {
		Title   string `json:"title"`
		DaysAgo int    `json:"days_ago"`
		URL     string `json:"url"`
	}
	now := time.Now()
	var result []HistoryItem
	for _, r := range notionResp.Results {
		if len(r.Properties.Title.Title) == 0 {
			continue
		}
		title := strings.ToLower(r.Properties.Title.Title[0].PlainText)
		matched := false
		for _, kw := range kws {
			kw = strings.TrimSpace(strings.ToLower(kw))
			if kw != "" && strings.Contains(title, kw) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		daysAgo := -1
		if r.Properties.Date.Date != nil && r.Properties.Date.Date.Start != "" {
			t, err := time.Parse("2006-01-02", r.Properties.Date.Date.Start)
			if err == nil {
				daysAgo = int(now.Sub(t).Hours() / 24)
			}
		}
		displayTitle := r.Properties.Title.Title[0].PlainText
		result = append(result, HistoryItem{Title: displayTitle, DaysAgo: daysAgo, URL: r.Properties.URL.URL})
	}
	if result == nil {
		result = []HistoryItem{}
	}
	// 발행일 최신순 정렬 후 1건만
	sort.Slice(result, func(i, j int) bool { return result[i].DaysAgo < result[j].DaysAgo })
	if len(result) > 1 {
		result = result[:1]
	}
	body, _ := json.Marshal(result)
	kwCacheSet(key, body)
	w.Header().Set("Content-Type", "application/json")
	w.Write(body)
}
