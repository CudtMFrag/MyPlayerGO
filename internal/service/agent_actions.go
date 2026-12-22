package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// The AI 接入 actions: thin wrappers over the app's own methods. Each one
// describes itself (GET /api), so an agent learns them from one call.

type agentParam struct {
	Name     string
	Type     string // string, number, integer, boolean, object, array
	Required bool
	Zh, En   string
	Enum     []string
}

type agentAction struct {
	name    string
	group   string
	zh, en  string
	params  []agentParam
	example map[string]any
	// mutates: it changes something (blocked in read-only mode; POST only).
	mutates bool
	run     func(s *agentServer, p map[string]any) (any, error)
	// confirm, for destructive actions, describes what will happen and
	// returns what runs once the user confirms in the library window.
	confirm func(s *agentServer, p map[string]any) (title, detail string, run func() (any, error), err error)
}

var agentActions []*agentAction

func agentActionByName(name string) (*agentAction, bool) {
	for _, a := range agentActions {
		if a.name == name {
			return a, true
		}
	}
	return nil, false
}

func bad(msg string) error { return agentErr(http.StatusBadRequest, "bad_params", msg) }

func init() {
	agentActions = []*agentAction{
		// --- player ---
		{name: "status", group: "player", zh: "当前播放状态：标题、位置/时长、是否暂停、音量、倍速、音轨字幕、章节、窗口是否全屏。", en: "What is playing: title, position/duration, paused, volume, speed, tracks, chapters, whether the window is full screen.", run: agentStatusAction},
		{name: "play", group: "player", mutates: true,
			zh: "播放。给出 query（按片名/文件名搜索，如 \"沙丘 2021\"、\"某剧 S01E03\"）、ref（search/browse/recently_added 返回的 ref）、path（本机文件路径，或服务器上的路径加 serverId）或 historyIndex（history 的序号）之一。剧集可加 season/episode。默认从上次位置继续。",
			en: "Play something. Give one of: query (search by title or file name, e.g. \"Dune 2021\", \"Show S01E03\"), ref (from search/browse/recently_added), path (a file on this PC, or a server path with serverId), historyIndex (from history). Series accept season/episode. Resumes where it stopped unless fromStart.",
			params: []agentParam{
				{Name: "query", Type: "string", Zh: "搜索词", En: "search words"},
				{Name: "ref", Type: "string", Zh: "条目 ref", En: "an item ref"},
				{Name: "path", Type: "string", Zh: "文件路径", En: "file path"},
				{Name: "serverId", Type: "string", Zh: "path 所在服务器（list_sources 的 id；本机省略）", En: "server of path (an id from list_sources; omit for this PC)"},
				{Name: "historyIndex", Type: "integer", Zh: "history 中的序号（0 = 最近）", En: "index in history (0 = latest)"},
				{Name: "season", Type: "integer", Zh: "季", En: "season"},
				{Name: "episode", Type: "integer", Zh: "集", En: "episode"},
				{Name: "startSec", Type: "number", Zh: "从第几秒开始", En: "start at this second"},
				{Name: "fromStart", Type: "boolean", Zh: "从头播放", En: "start from the beginning"},
				{Name: "muted", Type: "boolean", Zh: "静音开始", En: "start muted"},
			},
			example: map[string]any{"query": "Chapter Show", "season": 1, "episode": 1},
			run:     agentPlayAction},
		{name: "pause", group: "player", mutates: true, zh: "暂停。", en: "Pause.", run: func(s *agentServer, _ map[string]any) (any, error) {
			return s.withPlayer(func() error { return s.a.mpv.SetPause(true) })
		}},
		{name: "resume", group: "player", mutates: true, zh: "继续播放。", en: "Resume playback.", run: func(s *agentServer, _ map[string]any) (any, error) {
			return s.withPlayer(func() error { return s.a.mpv.SetPause(false) })
		}},
		{name: "toggle_pause", group: "player", mutates: true, zh: "播放/暂停切换。", en: "Toggle play/pause.", run: func(s *agentServer, _ map[string]any) (any, error) { return s.withPlayer(s.a.mpv.TogglePause) }},
		{name: "stop", group: "player", mutates: true, zh: "停止播放并关闭播放窗口（进度会保存）。", en: "Stop and close the player window (progress is saved).", run: func(s *agentServer, _ map[string]any) (any, error) {
			if !s.a.mpv.IsRunning() {
				return map[string]any{"stopped": false, "reason": "nothing is playing"}, nil
			}
			s.a.StopMpv()
			for i := 0; i < 30 && s.a.mpv.IsRunning(); i++ {
				time.Sleep(100 * time.Millisecond)
			}
			return map[string]any{"stopped": true}, nil
		}},
		{name: "seek", group: "player", mutates: true, zh: "跳转。seconds 为目标秒数；relative=true 时为相对当前位置（负数后退）；或用 percent（0-100）。", en: "Seek. seconds is the target time; with relative=true it moves from the current position (negative = back); or give percent (0-100).",
			params:  []agentParam{{Name: "seconds", Type: "number", Zh: "秒", En: "seconds"}, {Name: "relative", Type: "boolean", Zh: "相对跳转", En: "relative seek"}, {Name: "percent", Type: "number", Zh: "百分比", En: "percent"}},
			example: map[string]any{"seconds": -30, "relative": true},
			run:     agentSeekAction},
		{name: "set_volume", group: "player", mutates: true, zh: "音量 0-130，或 muted 静音开关。", en: "Volume 0-130, and/or muted.",
			params:  []agentParam{{Name: "volume", Type: "number", Zh: "音量", En: "volume"}, {Name: "muted", Type: "boolean", Zh: "静音", En: "mute"}},
			example: map[string]any{"volume": 60},
			run:     agentVolumeAction},
		{name: "set_speed", group: "player", mutates: true, zh: "倍速 0.25-4。", en: "Playback speed 0.25-4.", params: []agentParam{{Name: "speed", Type: "number", Required: true, Zh: "倍速", En: "speed"}}, example: map[string]any{"speed": 1.5},
			run: func(s *agentServer, p map[string]any) (any, error) {
				v, _ := pNum(p, "speed")
				if v < 0.25 || v > 4 {
					return nil, bad("speed must be 0.25-4")
				}
				return s.withPlayer(func() error { return s.a.mpv.SetSpeed(v) })
			}},
		{name: "next", group: "player", mutates: true, zh: "下一个（文件夹/剧集的下一集；没有时下一章节）。", en: "Next file of the folder or series (else next chapter).", run: func(s *agentServer, _ map[string]any) (any, error) { return s.skip(1) }},
		{name: "previous", group: "player", mutates: true, zh: "上一个（或上一章节）。", en: "Previous file (or chapter).", run: func(s *agentServer, _ map[string]any) (any, error) { return s.skip(-1) }},
		{name: "chapter", group: "player", mutates: true, zh: "跳到第 index 个章节（从 0 开始，见 status.chapters）。", en: "Go to chapter index (from 0, see status.chapters).", params: []agentParam{{Name: "index", Type: "integer", Required: true, Zh: "章节序号", En: "chapter index"}},
			run: func(s *agentServer, p map[string]any) (any, error) {
				i, _ := pInt(p, "index")
				n := len(s.a.mpv.Snapshot().Chapters)
				if i < 0 || i >= n {
					return nil, bad(fmt.Sprintf("index must be 0-%d", n-1))
				}
				return s.withPlayer(func() error { return s.a.mpv.SetChapter(i) })
			}},
		{name: "set_track", group: "player", mutates: true, zh: "切换音轨或字幕：type 为 audio / sub / sub2（第二字幕），id 取自 status.tracks；字幕 id=0 关闭。", en: "Choose a track: type audio / sub / sub2 (secondary subtitle), id from status.tracks; id 0 turns subtitles off.",
			params:  []agentParam{{Name: "type", Type: "string", Required: true, Enum: []string{"audio", "sub", "sub2"}, Zh: "类型", En: "kind"}, {Name: "id", Type: "integer", Required: true, Zh: "轨道 id", En: "track id"}},
			example: map[string]any{"type": "sub", "id": 2},
			run:     agentTrackAction},
		{name: "set_sub_delay", group: "player", mutates: true, zh: "字幕延迟（毫秒，正数推迟）。", en: "Subtitle delay in ms (positive = later).", params: []agentParam{{Name: "ms", Type: "integer", Required: true, Zh: "毫秒", En: "milliseconds"}}, example: map[string]any{"ms": 500},
			run: func(s *agentServer, p map[string]any) (any, error) {
				ms, _ := pInt(p, "ms")
				if ms < -60000 || ms > 60000 {
					return nil, bad("ms must be within ±60000")
				}
				return s.withPlayer(func() error { return s.a.MpvSetSubDelay(ms) })
			}},
		{name: "fullscreen", group: "player", mutates: true, zh: "播放窗口全屏：on=true/false，省略则切换。", en: "Player full screen: on=true/false, omit to toggle.", params: []agentParam{{Name: "on", Type: "boolean", Zh: "全屏", En: "full screen"}},
			run: agentFullscreenAction},
		{name: "screenshot", group: "player", mutates: true, zh: "截取当前画面（含字幕），存到截图文件夹并返回路径。", en: "Save the current frame (with subtitles) to the screenshot folder; returns the path.", run: agentScreenshotAction},

		// --- library ---
		{name: "search", group: "library", zh: "搜索媒体库：影片、剧集、单集、音乐、文件、文件夹、电视频道（与顶部搜索相同的匹配：拼音、繁简、错字、年份、S01E02）。返回的 ref 可直接 play。", en: "Search the library: films, series, episodes, music, files, folders, TV channels (the top bar's matcher: pinyin, traditional/simplified, typos, year, S01E02). Each hit's ref can be passed to play.",
			params:  []agentParam{{Name: "query", Type: "string", Required: true, Zh: "搜索词", En: "words"}, {Name: "scope", Type: "string", Enum: []string{"all", "library", "files", "iptv"}, Zh: "范围", En: "scope"}, {Name: "limit", Type: "integer", Zh: "每组最多几条（默认 8）", En: "hits per group (default 8)"}},
			example: map[string]any{"query": "chapter show s01e01"},
			run:     agentSearchAction},
		{name: "list_sources", group: "library", zh: "列出网络共享/媒体服务器（只有 id、名称、类型、状态，不含地址和账号）与本地文件夹收藏。", en: "List servers (id, name, type, status only: never addresses or accounts) and local folder shortcuts.", run: agentSourcesAction},
		{name: "browse", group: "library", zh: "列出一个文件夹：serverId（服务器）或 shortcutId（本地收藏）加 path（默认根目录）。媒体文件带 ref，可直接 play。", en: "List a folder: serverId (a server) or shortcutId (a local shortcut) plus path (default: its root). Media entries carry a ref for play.",
			params:  []agentParam{{Name: "serverId", Type: "string", Zh: "服务器 id", En: "server id"}, {Name: "shortcutId", Type: "string", Zh: "本地收藏 id", En: "shortcut id"}, {Name: "path", Type: "string", Zh: "路径", En: "path"}},
			example: map[string]any{"shortcutId": "sc-…", "path": "/"},
			run:     agentBrowseAction},
		{name: "history", group: "library", zh: "观看历史（最近在前）：标题、路径、进度、时间。", en: "Watch history (latest first): title, path, progress, time.", params: []agentParam{{Name: "limit", Type: "integer", Zh: "条数（默认 20）", En: "how many (default 20)"}}, run: agentHistoryAction},
		{name: "favorites", group: "library", zh: "收藏列表。", en: "Favourites.", run: agentFavoritesAction},
		{name: "recently_added", group: "library", zh: "媒体库里最近加入的文件（按修改时间）。", en: "Files added to the library most recently (by modification time).", params: []agentParam{{Name: "limit", Type: "integer", Zh: "条数（默认 20）", En: "how many (default 20)"}}, run: agentRecentAction},

		// --- scraping ---
		{name: "scrape_folder", group: "scraping", mutates: true, zh: "刮削一个文件夹（含子文件夹）的影片信息：serverId 或 shortcutId 加 path；force=true 重新匹配已匹配的。", en: "Scrape (match metadata for) a folder and its sub-folders: serverId or shortcutId plus path; force=true re-matches matched files.",
			params: []agentParam{{Name: "serverId", Type: "string", Zh: "服务器 id", En: "server id"}, {Name: "shortcutId", Type: "string", Zh: "本地收藏 id", En: "shortcut id"}, {Name: "path", Type: "string", Zh: "路径", En: "path"}, {Name: "force", Type: "boolean", Zh: "重新刮削", En: "re-scrape"}},
			run:    agentScrapeFolderAction},
		{name: "rematch", group: "scraping", mutates: true, zh: "重新匹配一个文件：key（unmatched 返回的）或 serverId+path；可给 name 作为搜索名（如 \"Dune 2021\"）。", en: "Match one file again: key (from unmatched) or serverId+path; name optionally gives the title to search (e.g. \"Dune 2021\").",
			params: []agentParam{{Name: "key", Type: "string", Zh: "条目 key", En: "item key"}, {Name: "serverId", Type: "string", Zh: "服务器 id（本机为 local）", En: "server id (local for this PC)"}, {Name: "path", Type: "string", Zh: "路径", En: "path"}, {Name: "name", Type: "string", Zh: "搜索名", En: "name to search"}},
			run:    agentRematchAction},
		{name: "unmatched", group: "scraping", zh: "没有匹配到影片信息的文件。", en: "Files that found no metadata match.", params: []agentParam{{Name: "limit", Type: "integer", Zh: "条数（默认 50）", En: "how many (default 50)"}}, run: agentUnmatchedAction},
		{name: "scrape_status", group: "scraping", zh: "刮削队列进度。", en: "Scraping queue progress.", run: func(s *agentServer, _ map[string]any) (any, error) { return s.a.MetaScrapeStatus(), nil }},

		// --- settings ---
		{name: "get_settings", group: "settings", zh: "读取可由智能体修改的设置：当前值、类型、可选值。", en: "Read the settings an agent may change: value, type, allowed values.", run: agentGetSettingsAction},
		{name: "set_settings", group: "settings", mutates: true, zh: "修改设置：values 为 {键: 值}，键见 get_settings（如 \"theme\"、\"subtitle.fontSize\"、\"hdr.toneMode\"）。", en: "Change settings: values is {key: value}, keys from get_settings (e.g. \"theme\", \"subtitle.fontSize\", \"hdr.toneMode\").",
			params:  []agentParam{{Name: "values", Type: "object", Required: true, Zh: "要改的设置", En: "settings to change"}},
			example: map[string]any{"values": map[string]any{"subtitle.fontSize": 44, "blurOff": true}},
			run:     agentSetSettingsAction},

		// --- IPTV ---
		{name: "iptv_search", group: "iptv", zh: "搜索电视直播频道（名称、频道号、分组）。", en: "Search live TV channels (name, number, group).", params: []agentParam{{Name: "query", Type: "string", Required: true, Zh: "搜索词", En: "words"}, {Name: "limit", Type: "integer", Zh: "条数（默认 20）", En: "how many (default 20)"}}, example: map[string]any{"query": "CCTV"}, run: agentIptvSearchAction},
		{name: "iptv_play", group: "iptv", mutates: true, zh: "播放频道：id（iptv_search 返回）、number（频道号）或 query（取最匹配的）。", en: "Play a channel: id (from iptv_search), number, or query (best match).",
			params: []agentParam{{Name: "id", Type: "string", Zh: "频道 id", En: "channel id"}, {Name: "number", Type: "integer", Zh: "频道号", En: "channel number"}, {Name: "query", Type: "string", Zh: "搜索词", En: "words"}},
			run:    agentIptvPlayAction},

		// --- tickets & stats ---
		{name: "tickets", group: "stats", zh: "观影票根（看完的影片/剧集，最近在前）。", en: "Cinema tickets (films and episodes watched to the end, latest first).", params: []agentParam{{Name: "limit", Type: "integer", Zh: "条数（默认 30）", En: "how many (default 30)"}}, run: agentTicketsAction},
		{name: "stats", group: "stats", zh: "观影统计：按年份的票根数与观看时长、历史条数。", en: "Viewing stats: tickets and hours per year, history size.", params: []agentParam{{Name: "year", Type: "integer", Zh: "只看某一年", En: "one year only"}}, run: agentStatsAction},

		// --- needs the user's confirmation ---
		{name: "clear_history", group: "confirm", mutates: true, zh: "清空观看历史（需要用户在软件里确认）。", en: "Clear the watch history (the user confirms in the app).", confirm: agentClearHistoryConfirm},
		{name: "reset_settings", group: "confirm", mutates: true, zh: "把一页设置恢复默认（需要用户确认）：scope 为 appearance / general / playback / subtitle / hdr / fonts / library / all。", en: "Reset a settings page to defaults (the user confirms): scope appearance / general / playback / subtitle / hdr / fonts / library / all.",
			params: []agentParam{{Name: "scope", Type: "string", Required: true, Enum: []string{"appearance", "general", "playback", "subtitle", "hdr", "fonts", "library", "all"}, Zh: "范围", En: "scope"}}, example: map[string]any{"scope": "subtitle"},
			confirm: agentResetConfirm},
		{name: "clear_search_index", group: "confirm", mutates: true, zh: "清空文件名搜索索引（需要用户确认；之后会重新建立）。", en: "Clear the file-name search index (the user confirms; it is rebuilt later).", confirm: agentClearIndexConfirm},
		{name: "rescrape_all", group: "confirm", mutates: true, zh: "重新刮削所有已知文件（需要用户确认；用户手动编辑的信息保留）。", en: "Re-scrape every known file (the user confirms; the user's own edits stay).", confirm: agentRescrapeAllConfirm},
		{name: "confirmation_status", group: "confirm", zh: "查询一个待确认操作：pending / confirmed / cancelled / expired，确认后附结果。", en: "State of a confirmation: pending / confirmed / cancelled / expired, with the result once confirmed.", params: []agentParam{{Name: "id", Type: "string", Required: true, Zh: "confirmId", En: "confirmId"}},
			run: func(s *agentServer, p map[string]any) (any, error) {
				id, _ := pStr(p, "id")
				return s.confirmStatus(id)
			}},
	}
}

/* ---------- self-description ---------- */

func agentSchema(a *agentAction) map[string]any {
	props := map[string]any{}
	req := []string{}
	for _, p := range a.params {
		d := map[string]any{"type": p.Type, "description": p.En + " / " + p.Zh}
		if len(p.Enum) > 0 {
			d["enum"] = p.Enum
		}
		props[p.Name] = d
		if p.Required {
			req = append(req, p.Name)
		}
	}
	return map[string]any{"type": "object", "properties": props, "required": req}
}

// agentDescribed is one action as GET /api lists it (fields in this order).
type agentDescribed struct {
	Name              string            `json:"name"`
	Group             string            `json:"group"`
	Method            string            `json:"method"`
	URL               string            `json:"url"`
	Changes           bool              `json:"changes"`
	NeedsConfirmation bool              `json:"needsConfirmation"`
	Description       map[string]string `json:"description"`
	Params            map[string]any    `json:"params"`
	Example           map[string]any    `json:"example"`
}

// agentDescription answers GET /api; the rules come before the long list,
// so an agent that reads only the start still sees them.
type agentDescription struct {
	App      string           `json:"app"`
	API      int              `json:"api"`
	BaseURL  string           `json:"baseUrl"`
	ReadOnly bool             `json:"readOnly"`
	Auth     string           `json:"auth"`
	Call     string           `json:"call"`
	Rules    []string         `json:"rules"`
	Actions  []agentDescribed `json:"actions"`
}

// describe answers GET /api: everything an agent needs, from one call.
func (s *agentServer) describe() agentDescription {
	s.mu.Lock()
	port, ro := s.port, s.cfg.ReadOnly
	s.mu.Unlock()
	base := agentBaseURL(port)
	acts := make([]agentDescribed, 0, len(agentActions))
	for _, a := range agentActions {
		ex := a.example
		if ex == nil {
			ex = map[string]any{}
		}
		method := "POST"
		if !a.mutates {
			method = "GET or POST"
		}
		acts = append(acts, agentDescribed{Name: a.name, Group: a.group, Method: method, URL: base + "/api/" + a.name, Changes: a.mutates, NeedsConfirmation: a.confirm != nil, Description: map[string]string{"zh": a.zh, "en": a.en}, Params: agentSchema(a), Example: ex})
	}
	return agentDescription{
		App:      "MyPlayerGO",
		API:      1,
		BaseURL:  base,
		ReadOnly: ro,
		Auth:     "Send the header Authorization: Bearer <token> with every request.",
		Call:     "POST " + base + "/api/<name> with a JSON object body (Content-Type: application/json; send UTF-8). Reading actions also take GET with query parameters. Replies are JSON: {\"status\":\"ok\",\"result\":…} or {\"status\":\"error\",\"error\":{\"code\",\"message\"}}; destructive actions reply 202 {\"status\":\"needs_confirmation\",\"confirmId\"} and wait for the user's click in MyPlayerGO.",
		Rules: []string{
			"Destructive actions only ask; the user must confirm them in MyPlayerGO's window. Ask the user first, tell them to look at the app, then poll confirmation_status.",
			"Never ask the user for passwords, server addresses or keys: this API never needs them and never returns them.",
			"When readOnly is true, only reading actions work (status, search, history...).",
			"To play: search, then play {\"ref\":…}; or play {\"query\":\"title S01E02\"}. Check status afterwards.",
			"Keep calls modest (a few per second at most).",
		},
		Actions: acts,
	}
}

/* ---------- parameters ---------- */

func pStr(p map[string]any, k string) (string, bool) {
	v, ok := p[k]
	if !ok || v == nil {
		return "", false
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	}
	return "", false
}

func pNum(p map[string]any, k string) (float64, bool) {
	v, ok := p[k]
	if !ok || v == nil {
		return 0, false
	}
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}

func pInt(p map[string]any, k string) (int, bool) {
	f, ok := pNum(p, k)
	if !ok || f != math.Trunc(f) || math.Abs(f) > 1e9 {
		return 0, false
	}
	return int(f), true
}

func pBool(p map[string]any, k string) (bool, bool) {
	v, ok := p[k]
	if !ok || v == nil {
		return false, false
	}
	switch x := v.(type) {
	case bool:
		return x, true
	case string:
		b, err := strconv.ParseBool(x)
		return b, err == nil
	}
	return false, false
}

// checkParams validates types and required parameters against the action's list.
func checkParams(a *agentAction, p map[string]any) error {
	for _, d := range a.params {
		v, has := p[d.Name]
		if !has || v == nil {
			if d.Required {
				return bad("missing parameter " + d.Name)
			}
			continue
		}
		ok := true
		switch d.Type {
		case "string":
			_, ok = pStr(p, d.Name)
		case "number":
			_, ok = pNum(p, d.Name)
		case "integer":
			_, ok = pInt(p, d.Name)
		case "boolean":
			_, ok = pBool(p, d.Name)
		case "object":
			_, ok = v.(map[string]any)
		case "array":
			_, ok = v.([]any)
		}
		if !ok {
			return bad(d.Name + " must be " + d.Type)
		}
		if len(d.Enum) > 0 {
			sv, _ := pStr(p, d.Name)
			found := false
			for _, e := range d.Enum {
				found = found || e == sv
			}
			if !found {
				return bad(d.Name + " must be one of " + strings.Join(d.Enum, ", "))
			}
		}
	}
	return nil
}

func limitOf(p map[string]any, def, max int) int {
	if n, ok := pInt(p, "limit"); ok && n > 0 {
		return min(n, max)
	}
	return def
}

/* ---------- helpers ---------- */

// agentCleanPath shows a path without what could be a secret: user info
// and key-like query parameters of URLs (a media server's api_key).
func agentCleanPath(p string) string {
	if !strings.Contains(p, "://") {
		return p
	}
	u, err := url.Parse(p)
	if err != nil {
		if i := strings.IndexAny(p, "?#"); i >= 0 {
			return p[:i]
		}
		return p
	}
	if u.User == nil && u.RawQuery == "" && u.Fragment == "" {
		return p
	}
	// Rebuilt by hand so the path stays readable (url.String escapes CJK).
	out := u.Scheme + "://" + u.Host + u.Path
	if u.RawQuery != "" {
		q := u.Query()
		for k := range q {
			lk := strings.ToLower(k)
			for _, bad := range []string{"key", "token", "auth", "pass", "secret", "sig", "session", "user"} {
				if strings.Contains(lk, bad) {
					q.Del(k)
					break
				}
			}
		}
		if enc := q.Encode(); enc != "" {
			out += "?" + enc
		}
	}
	return out
}

func (s *agentServer) withPlayer(f func() error) (any, error) {
	if !s.a.mpv.IsRunning() {
		return nil, agentErr(http.StatusConflict, "not_playing", "nothing is playing")
	}
	if err := f(); err != nil {
		return nil, err
	}
	time.Sleep(120 * time.Millisecond) // let mpv report the change
	return agentStatus(s.a), nil
}

func (s *agentServer) skip(dir int) (any, error) {
	if !s.a.mpv.IsRunning() {
		return nil, agentErr(http.StatusConflict, "not_playing", "nothing is playing")
	}
	if !s.a.skipFile(dir) {
		return nil, agentErr(http.StatusConflict, "no_more", "there is no next/previous file or chapter")
	}
	time.Sleep(300 * time.Millisecond)
	return agentStatus(s.a), nil
}

func agentStatus(a *AppAPI) map[string]any {
	snap := withAudio(a.mpv.Snapshot())
	open := snap.Running && len(a.playerWindows()) > 0
	if !open {
		// Nothing plays (or the player is closing: mpv quits right after).
		return map[string]any{"playing": false, "state": "idle", "playerOpen": false}
	}
	req := a.mpv.CurrentRequest()
	disp := req.DisplayPath
	if disp == "" {
		disp = req.Path
	}
	state := "playing"
	switch {
	case snap.Loading:
		state = "loading"
	case snap.Error != "":
		state = "error"
	case snap.EOF:
		state = "ended"
	case !snap.Playing:
		state = "paused"
	}
	tracks := []map[string]any{}
	for _, t := range snap.Tracks {
		if t.Type != "audio" && t.Type != "sub" {
			continue
		}
		tracks = append(tracks, map[string]any{"id": t.ID, "type": t.Type, "title": t.Title, "lang": t.Lang, "codec": t.Codec, "selected": t.Selected, "external": t.External, "default": t.Default, "forced": t.Forced})
	}
	chapters := []map[string]any{}
	for _, c := range snap.Chapters {
		chapters = append(chapters, map[string]any{"title": c.Title, "time": math.Round(c.Time*10) / 10})
	}
	ws := a.PlayerGetWindowState()
	out := map[string]any{
		"state":       state,
		"playing":     snap.Playing && !snap.Loading,
		"paused":      !snap.Playing,
		"title":       snap.Title,
		"path":        agentCleanPath(disp),
		"serverId":    req.ServerID,
		"position":    math.Round(snap.TimePos*10) / 10,
		"duration":    math.Round(snap.Duration*10) / 10,
		"volume":      math.Round(snap.Volume),
		"muted":       snap.Muted,
		"speed":       snap.Speed,
		"chapter":     snap.Chapter,
		"chapters":    chapters,
		"tracks":      tracks,
		"audioId":     snap.AudioID,
		"subId":       snap.SubID,
		"subDelayMs":  snap.SubDelayMs,
		"fullscreen":  ws.Fullscreen,
		"playerOpen":  open,
		"live":        snap.Live,
		"music":       snap.Audio,
		"hdrFormat":   snap.HdrFormat,
		"videoWidth":  snap.VideoWidth,
		"videoHeight": snap.VideoHeight,
		"videoCodec":  snap.VideoCodec,
	}
	if snap.Error != "" {
		out["error"] = snap.Error
	}
	if snap.Live {
		out["channelId"] = snap.ChannelID
	}
	return out
}

/* ---------- player actions ---------- */

func agentStatusAction(s *agentServer, _ map[string]any) (any, error) { return agentStatus(s.a), nil }

// resumeAt is where a file resumes from the history (0: from the start).
func (s *agentServer) resumeAt(path, mediaID string) (float64, store.HistoryEntry, bool) {
	st := s.a.store.Snapshot()
	for _, h := range st.History {
		if h.Path == path || (mediaID != "" && h.MediaID == mediaID) {
			if st.Settings.RememberProgress && (h.DurationSec <= 0 || h.PositionSec < h.DurationSec-20) {
				return math.Floor(h.PositionSec), h, true
			}
			return 0, h, true
		}
	}
	return 0, store.HistoryEntry{}, false
}

// agentPlayable: a file the player opens, never a program or a playlist
// that could point anywhere.
func agentPlayable(p string) bool {
	low := strings.ToLower(p)
	return vfs.IsVideoFile(p) || vfs.IsAudioFile(p) || strings.HasSuffix(low, ".iso") || strings.Contains(low, "bdmv")
}

func (s *agentServer) launch(req mpv.PlayRequest, p map[string]any) (any, error) {
	if fs, ok := pBool(p, "fromStart"); ok && fs {
		req.StartSec = 0
	}
	if st, ok := pNum(p, "startSec"); ok && st >= 0 {
		req.StartSec = st
	}
	req.NewWindow = false // the agent drives the one player it can see
	before := s.a.mpv.CurrentRequest()
	s.startMuted(p)
	if _, err := s.a.PlayMedia(req); err != nil {
		s.a.mpv.MuteNextLaunch(false)
		return nil, err
	}
	s.muteIfAsked(p, before)
	s.a.ShowPlayer()
	time.Sleep(400 * time.Millisecond)
	return agentStatus(s.a), nil
}

// startMuted asks mpv to open the next file muted (--mute=yes), so not a
// moment of sound plays; muteIfAsked then checks it held.
func (s *agentServer) startMuted(p map[string]any) {
	if m, ok := pBool(p, "muted"); ok && m {
		s.a.mpv.MuteNextLaunch(true)
	}
}

// muteIfAsked makes sure the new file is muted (play's muted): it waits
// for the new request to reach its first frame, mutes if the launch did
// not, and checks that it held.
func (s *agentServer) muteIfAsked(p map[string]any, before mpv.PlayRequest) {
	if m, ok := pBool(p, "muted"); !ok || !m {
		return
	}
	// The launch normally took the flag (startMuted); never leave it for
	// the user's next film.
	defer s.a.mpv.MuteNextLaunch(false)
	deadline := time.Now().Add(15 * time.Second)
	sameAfter := time.Now().Add(3 * time.Second) // the same file opened again
	for time.Now().Before(deadline) {
		cur, snap := s.a.mpv.CurrentRequest(), s.a.mpv.Snapshot()
		fresh := cur.Path != before.Path || cur.MediaID != before.MediaID || time.Now().After(sameAfter)
		if fresh && snap.Running && !snap.Loading {
			if snap.Muted {
				return
			}
			_ = s.a.mpv.SetVolume(snap.Volume, true)
			time.Sleep(150 * time.Millisecond)
			continue
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func agentPlayAction(s *agentServer, p map[string]any) (any, error) {
	if ref, ok := pStr(p, "ref"); ok && ref != "" {
		if strings.HasPrefix(ref, "r") {
			it, found := s.lookupRef(ref)
			if !found {
				return nil, bad("unknown ref (refs last for this run of the app; search again)")
			}
			start, _, _ := s.resumeAt(it.Path, it.MediaID)
			return s.launch(mpv.PlayRequest{Path: it.Path, Title: it.Title, ServerID: it.ServerID, MediaID: it.MediaID, ReportItemID: it.RemoteID, LogoURL: it.LogoURL, HasBlurayMenu: it.HasBlurayMenu, StartSec: start}, p)
		}
		// A search hit of the library window.
		return s.frontPlay(map[string]any{"key": ref, "season": p["season"], "episode": p["episode"], "fromStart": p["fromStart"]}, p)
	}
	if path, ok := pStr(p, "path"); ok && path != "" {
		serverID, _ := pStr(p, "serverId")
		start, h, known := s.resumeAt(path, "")
		if serverID == "" && known {
			serverID = h.ServerID
		}
		if serverID == "" || serverID == "local" {
			serverID = "local"
			if !filepath.IsAbs(path) {
				return nil, bad("path must be an absolute path on this PC (or give serverId)")
			}
			if _, err := os.Stat(path); err != nil {
				return nil, bad("no such file: " + path)
			}
		} else if _, found := s.a.serverByID(serverID); !found {
			return nil, bad("unknown serverId (see list_sources)")
		}
		if !agentPlayable(path) {
			return nil, bad("not a video, music or disc file")
		}
		mediaID := "file:" + path
		title := ""
		if known {
			mediaID, title = h.MediaID, h.Title
		}
		return s.launch(mpv.PlayRequest{Path: path, Title: title, ServerID: serverID, MediaID: mediaID, StartSec: start, HasBlurayMenu: strings.HasSuffix(strings.ToLower(path), ".iso") || strings.Contains(strings.ToLower(path), "bdmv")}, p)
	}
	if idx, ok := pInt(p, "historyIndex"); ok {
		hist := s.a.store.Snapshot().History
		if idx < 0 || idx >= len(hist) {
			return nil, bad(fmt.Sprintf("historyIndex must be 0-%d", len(hist)-1))
		}
		h := hist[idx]
		start, _, _ := s.resumeAt(h.Path, h.MediaID)
		return s.launch(mpv.PlayRequest{Path: h.Path, Title: h.Title, ServerID: h.ServerID, MediaID: h.MediaID, ReportItemID: h.RemoteID, StartSec: start, HasBlurayMenu: h.Container == "BDMV" || h.Container == "ISO"}, p)
	}
	if q, ok := pStr(p, "query"); ok && q != "" {
		return s.frontPlay(map[string]any{"query": q, "season": p["season"], "episode": p["episode"], "fromStart": p["fromStart"]}, p)
	}
	return nil, bad("give one of query, ref, path or historyIndex")
}

// frontPlay plays through the library window (the search's own items,
// resume points and queue); without that window, the Go fallback search.
func (s *agentServer) frontPlay(args map[string]any, p map[string]any) (any, error) {
	before := s.a.mpv.CurrentRequest()
	s.startMuted(p)
	res, ok, err := s.front("play", args)
	if err != nil || !ok {
		s.a.mpv.MuteNextLaunch(false)
	}
	if err != nil {
		return nil, err
	}
	if ok {
		if m, _ := res.(map[string]any); m == nil || m["error"] != nil {
			s.a.mpv.MuteNextLaunch(false)
		}
		m, _ := res.(map[string]any)
		if m == nil {
			return nil, agentErr(http.StatusNotFound, "not_found", "nothing playable found")
		}
		if e, _ := m["error"].(string); e != "" {
			return nil, agentErr(http.StatusNotFound, "not_found", e)
		}
		s.muteIfAsked(p, before)
		time.Sleep(900 * time.Millisecond)
		return map[string]any{"played": m["played"], "status": agentStatus(s.a)}, nil
	}
	q, _ := args["query"].(string)
	if q == "" {
		return nil, bad("this ref needs the library window; search again")
	}
	for _, h := range s.fallbackSearch(q, 1) {
		if r, _ := h["ref"].(string); r != "" {
			return agentPlayAction(s, map[string]any{"ref": r, "fromStart": p["fromStart"], "startSec": p["startSec"], "muted": p["muted"]})
		}
	}
	return nil, agentErr(http.StatusNotFound, "not_found", "nothing playable matches "+strconv.Quote(q))
}

func agentSeekAction(s *agentServer, p map[string]any) (any, error) {
	snap := s.a.mpv.Snapshot()
	if pct, ok := pNum(p, "percent"); ok {
		if pct < 0 || pct > 100 || snap.Duration <= 0 {
			return nil, bad("percent must be 0-100 (and the file must have a length)")
		}
		return s.withPlayer(func() error { return s.a.mpv.Seek(snap.Duration*pct/100, false) })
	}
	sec, ok := pNum(p, "seconds")
	if !ok {
		return nil, bad("give seconds or percent")
	}
	rel, _ := pBool(p, "relative")
	if !rel && sec < 0 {
		return nil, bad("an absolute position can't be negative (use relative=true to go back)")
	}
	return s.withPlayer(func() error { return s.a.mpv.Seek(sec, rel) })
}

func agentVolumeAction(s *agentServer, p map[string]any) (any, error) {
	snap := s.a.mpv.Snapshot()
	vol, hasVol := pNum(p, "volume")
	muted, hasMute := pBool(p, "muted")
	if !hasVol && !hasMute {
		return nil, bad("give volume and/or muted")
	}
	if !hasVol {
		vol = snap.Volume
	}
	if !hasMute {
		muted = snap.Muted
	}
	if vol < 0 || vol > 130 {
		return nil, bad("volume must be 0-130")
	}
	return s.withPlayer(func() error { return s.a.mpv.SetVolume(vol, muted) })
}

func agentTrackAction(s *agentServer, p map[string]any) (any, error) {
	kind, _ := pStr(p, "type")
	id, _ := pInt(p, "id")
	if id < 0 || (id == 0 && kind == "audio") {
		return nil, bad("id must be a track id from status.tracks (0 turns subtitles off)")
	}
	if id > 0 {
		want := "sub"
		if kind == "audio" {
			want = "audio"
		}
		found := false
		for _, t := range s.a.mpv.Snapshot().Tracks {
			found = found || (t.ID == id && t.Type == want)
		}
		if !found {
			return nil, bad("no " + want + " track with that id (see status.tracks)")
		}
	}
	return s.withPlayer(func() error { return s.a.mpv.SetTrack(kind, id) })
}

func agentFullscreenAction(s *agentServer, p map[string]any) (any, error) {
	ps := s.a.playerShell()
	ps.mu.Lock()
	w := ps.win
	ps.mu.Unlock()
	if w == nil || w.IsDestroyed() {
		return nil, agentErr(http.StatusConflict, "not_playing", "the player window is not open")
	}
	cur := s.a.PlayerGetWindowState().Fullscreen
	on, has := pBool(p, "on")
	if !has {
		on = !cur
	}
	if on != cur {
		s.a.PlayerWindowAction(context.Background(), "fullscreen")
		time.Sleep(300 * time.Millisecond)
	}
	return agentStatus(s.a), nil
}

func agentScreenshotAction(s *agentServer, _ map[string]any) (any, error) {
	snap := withAudio(s.a.mpv.Snapshot())
	if !snap.Running || snap.Audio {
		return nil, agentErr(http.StatusConflict, "not_playing", "no video is playing")
	}
	dir := expandUserPath(s.a.store.Snapshot().Settings.ScreenshotFolder)
	if dir == "" {
		dir = defaultShotDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	out := filepath.Join(dir, "MyPlayerGO-"+time.Now().Format("20060102-150405")+".png")
	if err := s.a.mpv.ScreenshotTo(out); err != nil {
		return nil, err
	}
	return map[string]any{"path": out}, nil
}

/* ---------- library ---------- */

// front calls window.__mpgAgent.<method>(args) in the library window
// (components/AgentBridge.tsx). ok is false when there is no such window
// or bridge (a standalone player, the bridge not mounted yet).
func (s *agentServer) front(method string, args map[string]any) (any, bool, error) {
	if s.noEmit {
		return nil, false, nil
	}
	s.a.mu.Lock()
	mw := s.a.mainWin
	s.a.mu.Unlock()
	if mw == nil || mw.IsDestroyed() || mw.Page() == nil {
		return nil, false, nil
	}
	raw, _ := json.Marshal(args)
	code := fmt.Sprintf(`(window.__mpgAgent && window.__mpgAgent.%s) ? window.__mpgAgent.%s(%s) : {"__noBridge": true}`, method, method, raw)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	v, err := mw.Page().EvalContext(ctx, code)
	if err != nil {
		return nil, false, err
	}
	if m, ok := v.(map[string]any); ok && m["__noBridge"] == true {
		return nil, false, nil
	}
	return v, true, nil
}

func agentSearchAction(s *agentServer, p map[string]any) (any, error) {
	q, _ := pStr(p, "query")
	if q == "" {
		return nil, bad("query is empty")
	}
	scope, _ := pStr(p, "scope")
	if scope == "" {
		scope = "all"
	}
	limit := limitOf(p, 8, 50)
	res, ok, err := s.front("search", map[string]any{"query": q, "scope": scope, "limit": limit})
	if err != nil {
		return nil, err
	}
	if ok {
		return res, nil
	}
	return map[string]any{"query": q, "source": "fallback", "hits": s.fallbackSearch(q, limit*3)}, nil
}

// agentFold lowercases and folds full-width letters, for the fallback
// search (the real matcher lives in the library window).
func agentFold(x string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(x) {
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		}
		switch r {
		case '.', '_', '-', '[', ']', '(', ')', ',', '·', '　':
			r = ' '
		}
		b.WriteRune(r)
	}
	return " " + strings.Join(strings.Fields(b.String()), " ") + " "
}

func agentMatches(hay, q string) bool {
	h := agentFold(hay)
	for _, w := range strings.Fields(agentFold(q)) {
		if !strings.Contains(h, w) {
			return false
		}
	}
	return true
}

// fallbackSearch: the library index and the history, by words.
func (s *agentServer) fallbackSearch(q string, limit int) []map[string]any {
	out := []map[string]any{}
	seen := map[string]bool{}
	for _, it := range s.a.GetCachedLibrary() {
		if len(out) >= limit {
			break
		}
		if seen[it.Path] || !agentMatches(it.Title+" "+it.OriginalTitle+" "+it.EpisodeLabel+" "+filepath.Base(it.Path)+" "+strconv.Itoa(it.Year), q) {
			continue
		}
		seen[it.Path] = true
		out = append(out, s.itemHit(it))
	}
	for _, h := range s.a.store.Snapshot().History {
		if len(out) >= limit {
			break
		}
		if seen[h.Path] || !agentMatches(h.Title+" "+filepath.Base(h.Path), q) {
			continue
		}
		seen[h.Path] = true
		out = append(out, map[string]any{"group": "history", "title": h.Title, "path": agentCleanPath(h.Path), "ref": s.ref(agentRefItem{Path: h.Path, Title: h.Title, ServerID: h.ServerID, MediaID: h.MediaID, RemoteID: h.RemoteID})})
	}
	return out
}

func (s *agentServer) itemHit(it vfs.MediaItem) map[string]any {
	path := it.Path
	if it.StreamURL != "" && !strings.Contains(it.StreamURL, "/stream/smb/") && !strings.Contains(it.StreamURL, "/stream/webdav/") && !strings.Contains(it.StreamURL, "/stream/rfs/") {
		path = it.StreamURL // a media server's stream (as the library plays it)
	}
	h := map[string]any{"group": "library", "title": it.Title, "kind": it.Kind, "path": agentCleanPath(it.Path), "serverId": it.ServerID,
		"ref": s.ref(agentRefItem{Path: path, Title: it.Title, ServerID: it.ServerID, MediaID: it.ID, RemoteID: it.RemoteID, HasBlurayMenu: it.HasBlurayMenu})}
	if it.Year > 0 {
		h["year"] = it.Year
	}
	if it.EpisodeLabel != "" {
		h["episode"] = it.EpisodeLabel
	}
	if it.OriginalTitle != "" && it.OriginalTitle != it.Title {
		h["originalTitle"] = it.OriginalTitle
	}
	return h
}

func agentSourcesAction(s *agentServer, _ map[string]any) (any, error) {
	st := s.a.store.Snapshot()
	servers := []map[string]any{}
	for _, srv := range st.Servers {
		servers = append(servers, map[string]any{"id": srv.ID, "name": srv.Name, "type": srv.Protocol, "status": srv.Status, "pinned": srv.Pinned})
	}
	shortcuts := []map[string]any{}
	for _, sc := range visibleShortcuts(st) {
		shortcuts = append(shortcuts, map[string]any{"id": sc.ID, "name": sc.Name, "path": sc.Path})
	}
	return map[string]any{"servers": servers, "shortcuts": shortcuts}, nil
}

func (s *agentServer) listFolder(p map[string]any) (vfs.Listing, string, string, error) {
	path, _ := pStr(p, "path")
	if sid, ok := pStr(p, "shortcutId"); ok && sid != "" {
		l, err := s.a.ListLocalDirectory(sid, path)
		return l, "shortcut", sid, err
	}
	if sid, ok := pStr(p, "serverId"); ok && sid != "" {
		if path == "" {
			path = "/"
		}
		l, err := s.a.ListDirectory(sid, path)
		return l, "server", sid, err
	}
	return vfs.Listing{}, "", "", bad("give serverId or shortcutId (see list_sources)")
}

func agentBrowseAction(s *agentServer, p map[string]any) (any, error) {
	l, _, _, err := s.listFolder(p)
	if err != nil {
		var ae *agentError
		if errors.As(err, &ae) {
			return nil, err
		}
		return nil, agentErr(http.StatusBadGateway, "list_failed", err.Error())
	}
	entries := []map[string]any{}
	for _, e := range l.Entries {
		m := map[string]any{"name": e.Name, "kind": e.Kind, "path": agentCleanPath(e.Path)}
		if e.Size > 0 {
			m["size"] = e.Size
		}
		if e.ModTime > 0 {
			m["modified"] = time.UnixMilli(e.ModTime).Format(time.RFC3339)
		}
		if e.Year > 0 {
			m["year"] = e.Year
		}
		if e.Media != nil && e.Media.Path != "" {
			m["ref"] = s.itemHit(*e.Media)["ref"]
		}
		entries = append(entries, m)
	}
	return map[string]any{"path": l.Path, "title": l.Title, "entries": entries}, nil
}

func agentHistoryAction(s *agentServer, p map[string]any) (any, error) {
	hist := s.a.store.Snapshot().History
	n := min(limitOf(p, 20, 100), len(hist))
	out := make([]map[string]any, 0, n)
	for i, h := range hist[:n] {
		prog := 0.0
		if h.DurationSec > 0 {
			prog = math.Round(h.PositionSec/h.DurationSec*1000) / 10
		}
		out = append(out, map[string]any{"index": i, "title": h.Title, "path": agentCleanPath(h.Path), "serverId": h.ServerID, "positionSec": math.Round(h.PositionSec), "durationSec": math.Round(h.DurationSec), "progressPercent": prog, "finished": h.DurationSec > 0 && h.PositionSec >= h.DurationSec, "playedAt": time.UnixMilli(h.PlayedAt).Format(time.RFC3339)})
	}
	return map[string]any{"total": len(hist), "items": out}, nil
}

func agentFavoritesAction(s *agentServer, _ map[string]any) (any, error) {
	st := s.a.store.Snapshot()
	byID := map[string]vfs.MediaItem{}
	for _, it := range s.a.GetCachedLibrary() {
		byID[it.ID] = it
	}
	out := []map[string]any{}
	for _, id := range st.FavoriteIDs {
		if it, ok := byID[id]; ok {
			out = append(out, s.itemHit(it))
			continue
		}
		title := ""
		for _, h := range st.History {
			if h.MediaID == id {
				title = h.Title
				break
			}
		}
		out = append(out, map[string]any{"id": id, "title": title})
	}
	return map[string]any{"items": out}, nil
}

func agentRecentAction(s *agentServer, p map[string]any) (any, error) {
	items := s.a.GetCachedLibrary()
	sort.SliceStable(items, func(i, j int) bool { return items[i].ModTime > items[j].ModTime })
	n := min(limitOf(p, 20, 100), len(items))
	out := make([]map[string]any, 0, n)
	for _, it := range items[:n] {
		h := s.itemHit(it)
		if it.ModTime > 0 {
			h["modified"] = time.UnixMilli(it.ModTime).Format(time.RFC3339)
		}
		out = append(out, h)
	}
	return map[string]any{"items": out}, nil
}

/* ---------- scraping ---------- */

func agentScrapeFolderAction(s *agentServer, p map[string]any) (any, error) {
	path, _ := pStr(p, "path")
	force, _ := pBool(p, "force")
	if sid, ok := pStr(p, "shortcutId"); ok && sid != "" {
		return s.a.MetaScrapeFolder("shortcut", sid, path, force)
	}
	if sid, ok := pStr(p, "serverId"); ok && sid != "" {
		if path == "" {
			path = "/"
		}
		return s.a.MetaScrapeFolder("server", sid, path, force)
	}
	return nil, bad("give serverId or shortcutId (see list_sources)")
}

func agentRematchAction(s *agentServer, p map[string]any) (any, error) {
	key, _ := pStr(p, "key")
	if key == "" {
		sid, _ := pStr(p, "serverId")
		path, _ := pStr(p, "path")
		if path == "" {
			return nil, bad("give key, or serverId and path")
		}
		if sid == "" {
			sid = "local"
		}
		key = sid + "|" + path
	}
	_, path, _ := strings.Cut(key, "|")
	name, _ := pStr(p, "name")
	if name == "" {
		name = filepath.Base(strings.ReplaceAll(path, "\\", "/"))
	}
	return map[string]any{"queued": s.a.MetaRescrape([]MetaReq{{Key: key, Name: name}})}, nil
}

func agentUnmatchedAction(s *agentServer, p map[string]any) (any, error) {
	keys := s.a.meta().store.Failures()
	sort.Strings(keys)
	n := min(limitOf(p, 50, 500), len(keys))
	out := make([]map[string]any, 0, n)
	for _, k := range keys[:n] {
		sid, path, _ := strings.Cut(k, "|")
		out = append(out, map[string]any{"key": k, "serverId": sid, "path": agentCleanPath(path), "name": filepath.Base(strings.ReplaceAll(path, "\\", "/"))})
	}
	return map[string]any{"total": len(keys), "items": out}, nil
}

/* ---------- settings ---------- */

// agentSetting is a setting an agent may read and change. Never: the TMDB
// key, accounts and server credentials, the file association, the Java
// folder or anything else that runs a program or writes outside the app.
type agentSetting struct {
	Key  string // "theme", "subtitle.fontSize", "hdr.toneMode"
	Type string // bool, int, string, strings
	Enum []string
	Min  int
	Max  int
	Re   *regexp.Regexp
}

var (
	reHexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	reAccent   = regexp.MustCompile(`^(#[0-9a-fA-F]{6}|[a-z][a-z0-9-]{1,23})$`)
	reLang     = regexp.MustCompile(`^[A-Za-z]{2,8}(-[A-Za-z0-9]{2,8})?$`)
	reName     = regexp.MustCompile(`^[^\x00-\x1f]{0,80}$`)
)

var agentSettings = []agentSetting{
	{Key: "theme", Type: "string", Enum: []string{"light", "dark", "system"}},
	{Key: "accent", Type: "string", Re: reAccent},
	{Key: "windowMaterial", Type: "string", Enum: []string{"solid", "system"}},
	{Key: "motion", Type: "string", Enum: []string{"full", "reduced"}},
	{Key: "blurOff", Type: "bool"},
	{Key: "language", Type: "string", Enum: []string{"zh-CN", "en-US"}},
	{Key: "homeStyle", Type: "string", Enum: []string{"welcome", "library", "media"}},
	{Key: "closeToTray", Type: "bool"},
	{Key: "standaloneOnOpen", Type: "bool"},
	{Key: "audioLangs", Type: "strings", Re: reLang},
	{Key: "subLangs", Type: "strings", Re: reLang},
	{Key: "autoLoadExternalSub", Type: "bool"},
	{Key: "seekForwardSec", Type: "int", Min: -1, Max: 60},
	{Key: "seekBackSec", Type: "int", Min: -1, Max: 60},
	{Key: "skipAutoIntro", Type: "bool"},
	{Key: "skipAutoOutro", Type: "bool"},
	{Key: "skipNext", Type: "bool"},
	{Key: "hwdecMode", Type: "string", Enum: []string{"d3d11va", "d3d11va-copy", "auto-copy", "videotoolbox", "auto", "software"}},
	{Key: "rememberProgress", Type: "bool"},
	{Key: "hideHdrSplash", Type: "bool"},
	{Key: "ticketPromptOff", Type: "bool"},
	{Key: "multiInstance", Type: "bool"},
	{Key: "endAction", Type: "string", Enum: []string{"pause", "close", "loop"}},
	{Key: "scrubPreview", Type: "string", Enum: []string{"auto", "on", "off"}},
	{Key: "showNetSpeed", Type: "bool"},
	{Key: "fullscreenHideChrome", Type: "string", Enum: store.FullscreenHideChoices},
	{Key: "screenshotButton", Type: "bool"},
	{Key: "screenshotMode", Type: "string", Enum: []string{"clipboard", "saveas", "folder"}},
	{Key: "screenshotCopy", Type: "bool"},
	{Key: "frameThumbs", Type: "string", Enum: []string{"auto", "on", "off"}},
	{Key: "cacheSizeMb", Type: "int", Min: 64, Max: 4096},
	{Key: "prefetchThreads", Type: "int", Min: 2, Max: 16},
	{Key: "scrapeEnabled", Type: "bool"},
	{Key: "scrapeAuto", Type: "bool"},
	{Key: "scrapeNfoOnline", Type: "bool"},
	{Key: "showScrapedTitle", Type: "bool"},
	{Key: "scrapeProviders", Type: "strings", Enum: []string{"tmdb", "bangumi", "tvmaze", "itunes"}},
	{Key: "scrapeLanguage", Type: "string", Enum: []string{"", "zh-CN", "zh-TW", "zh-HK", "en-US", "ja-JP", "ko-KR"}},
	{Key: "scrapeRegion", Type: "string", Re: regexp.MustCompile(`^([A-Z]{2})?$`)},
	{Key: "searchIndexOff", Type: "bool"},
	{Key: "searchOnlineOff", Type: "bool"},
	{Key: "searchHistoryOff", Type: "bool"},
	{Key: "searchExclude", Type: "strings", Re: reName},
	{Key: "blurayMenuEnabled", Type: "bool"},
	{Key: "discMenuKeep", Type: "bool"},
	{Key: "updateCheckOff", Type: "bool"},
	{Key: "updateCheckDays", Type: "int", Min: 1, Max: 7, Enum: []string{"1", "3", "7"}},
	{Key: "updateDownloadOff", Type: "bool"},
	{Key: "extAutoUpdateOff", Type: "bool"},
	{Key: "downloadConcurrency", Type: "int", Min: 1, Max: 3},
	{Key: "downloadLimitMBps", Type: "int", Min: 0, Max: 20, Enum: []string{"0", "2", "5", "10", "20"}},
	{Key: "downloadKeepWhilePlaying", Type: "bool"},
	{Key: "downloadDeleteWatched", Type: "bool"},
	{Key: "fallbackFont", Type: "string", Re: reName},
	{Key: "subtitle.fontSize", Type: "int", Min: 16, Max: 96},
	{Key: "subtitle.globalScale", Type: "int", Min: 50, Max: 200},
	{Key: "subtitle.scaleX", Type: "int", Min: 50, Max: 200},
	{Key: "subtitle.scaleY", Type: "int", Min: 50, Max: 200},
	{Key: "subtitle.verticalPos", Type: "int", Min: 0, Max: 150},
	{Key: "subtitle.delayMs", Type: "int", Min: -60000, Max: 60000},
	{Key: "subtitle.textColor", Type: "string", Re: reHexColor},
	{Key: "subtitle.outlineColor", Type: "string", Re: reHexColor},
	{Key: "subtitle.bold", Type: "bool"},
	{Key: "subtitle.italic", Type: "bool"},
	{Key: "subtitle.outline", Type: "bool"},
	{Key: "subtitle.shadow", Type: "bool"},
	{Key: "subtitle.background", Type: "bool"},
	{Key: "subtitle.backgroundOpacity", Type: "int", Min: 0, Max: 100},
	{Key: "subtitle.fontFamily", Type: "string", Re: reName},
	{Key: "subtitle.secondaryPos", Type: "string", Enum: []string{"top", "bottom"}},
	{Key: "subtitle.sdrPeak", Type: "bool"},
	{Key: "subtitle.sdrPeakLevel", Type: "int", Min: 0, Max: 100},
	{Key: "subtitle.posDialogueOnly", Type: "bool"},
	{Key: "hdr.toneMode", Type: "string", Enum: []string{"standard", "detail", "bright", "dynamic"}},
	{Key: "hdr.clipPeak", Type: "int", Min: 0, Max: 10000},
	{Key: "hdr.targetPeak", Type: "int", Min: 0, Max: 10000},
	{Key: "hdr.computePeak", Type: "bool"},
}

func agentSettingByKey(k string) (agentSetting, bool) {
	for _, s := range agentSettings {
		if s.Key == k {
			return s, true
		}
	}
	return agentSetting{}, false
}

// agentCurrentSettings reads the whitelisted values from the state.
func agentCurrentSettings(st store.State) map[string]json.RawMessage {
	sets, sub, hdr := fieldsOf(st.Settings), fieldsOf(st.DefaultSubtitleStyle), fieldsOf(st.DefaultHdrMap)
	out := map[string]json.RawMessage{}
	for _, d := range agentSettings {
		src, k := sets, d.Key
		if after, ok := strings.CutPrefix(d.Key, "subtitle."); ok {
			src, k = sub, after
		} else if after, ok := strings.CutPrefix(d.Key, "hdr."); ok {
			src, k = hdr, after
		}
		if v, ok := src[k]; ok {
			out[d.Key] = v
		} else {
			// An omitempty field at its zero value.
			switch d.Type {
			case "bool":
				out[d.Key] = json.RawMessage("false")
			case "int":
				out[d.Key] = json.RawMessage("0")
			case "strings":
				out[d.Key] = json.RawMessage("[]")
			default:
				out[d.Key] = json.RawMessage(`""`)
			}
		}
	}
	return out
}

func agentGetSettingsAction(s *agentServer, _ map[string]any) (any, error) {
	cur := agentCurrentSettings(s.a.store.Snapshot())
	list := make([]map[string]any, 0, len(agentSettings))
	for _, d := range agentSettings {
		m := map[string]any{"key": d.Key, "type": d.Type, "value": cur[d.Key]}
		if len(d.Enum) > 0 {
			m["allowed"] = d.Enum
		}
		if d.Type == "int" {
			m["min"], m["max"] = d.Min, d.Max
		}
		if d.Re == reHexColor {
			m["format"] = "#rrggbb"
		}
		list = append(list, m)
	}
	return map[string]any{"settings": list}, nil
}

// agentSettingsPatch validates values against the whitelist and turns them
// into a settings patch (instance_sync.go's format).
func agentSettingsPatch(values map[string]any) (settingsPatch, error) {
	p := settingsPatch{Settings: map[string]json.RawMessage{}, Subtitle: map[string]json.RawMessage{}, Hdr: map[string]json.RawMessage{}}
	if len(values) == 0 {
		return p, bad("values is empty")
	}
	if len(values) > 40 {
		return p, bad("too many values at once")
	}
	for k, v := range values {
		d, ok := agentSettingByKey(k)
		if !ok {
			return p, agentErr(http.StatusForbidden, "setting_forbidden", "setting "+strconv.Quote(k)+" can't be changed by an agent (see get_settings)")
		}
		raw, err := agentSettingValue(d, v)
		if err != nil {
			return p, bad(k + ": " + err.Error())
		}
		switch {
		case strings.HasPrefix(k, "subtitle."):
			p.Subtitle[strings.TrimPrefix(k, "subtitle.")] = raw
		case strings.HasPrefix(k, "hdr."):
			p.Hdr[strings.TrimPrefix(k, "hdr.")] = raw
		default:
			p.Settings[k] = raw
		}
	}
	return p, nil
}

func inEnum(enum []string, v string) bool {
	if len(enum) == 0 {
		return true
	}
	for _, e := range enum {
		if e == v {
			return true
		}
	}
	return false
}

func agentSettingValue(d agentSetting, v any) (json.RawMessage, error) {
	var out any
	switch d.Type {
	case "bool":
		b, ok := v.(bool)
		if !ok {
			return nil, errors.New("must be true or false")
		}
		out = b
	case "int":
		f, ok := v.(float64)
		if !ok || f != math.Trunc(f) {
			return nil, errors.New("must be a whole number")
		}
		if int(f) < d.Min || int(f) > d.Max {
			return nil, fmt.Errorf("must be %d-%d", d.Min, d.Max)
		}
		if !inEnum(d.Enum, strconv.Itoa(int(f))) {
			return nil, errors.New("must be one of " + strings.Join(d.Enum, ", "))
		}
		out = int(f)
	case "string":
		str, ok := v.(string)
		if !ok {
			return nil, errors.New("must be text")
		}
		if !inEnum(d.Enum, str) {
			return nil, errors.New("must be one of " + strings.Join(d.Enum, ", "))
		}
		if d.Re != nil && !d.Re.MatchString(str) {
			return nil, errors.New("has a wrong format")
		}
		out = str
	case "strings":
		arr, ok := v.([]any)
		if !ok || len(arr) > 30 {
			return nil, errors.New("must be a list of text (at most 30)")
		}
		list := make([]string, 0, len(arr))
		for _, x := range arr {
			str, ok := x.(string)
			if !ok || !inEnum(d.Enum, str) || (d.Re != nil && !d.Re.MatchString(str)) {
				return nil, errors.New("has a wrong item")
			}
			list = append(list, str)
		}
		out = list
	default:
		return nil, errors.New("unsupported")
	}
	return json.Marshal(out)
}

func agentSetSettingsAction(s *agentServer, p map[string]any) (any, error) {
	values, _ := p["values"].(map[string]any)
	patch, err := agentSettingsPatch(values)
	if err != nil {
		return nil, err
	}
	return s.a.agentApplySettings(patch)
}

// agentApplySettings saves a validated patch and makes it take effect the
// way the settings page would: open windows follow, a playing film takes
// the new subtitle style and HDR mapping.
func (a *AppAPI) agentApplySettings(patch settingsPatch) (any, error) {
	prev := a.store.Snapshot()
	if err := a.applySettingsPatch("agent", patch); err != nil {
		return nil, err
	}
	next := a.store.Snapshot()
	if next.Settings.Theme != prev.Settings.Theme {
		a.SetTheme(next.Settings.Theme)
	}
	if a.mpv.IsRunning() {
		if next.DefaultSubtitleStyle != prev.DefaultSubtitleStyle {
			_ = a.mpv.ApplySubtitleStyle(next.DefaultSubtitleStyle)
		}
		if next.DefaultHdrMap != prev.DefaultHdrMap {
			_ = a.mpv.ApplyHdrMap(next.DefaultHdrMap)
		}
	}
	if next.DefaultSubtitleStyle != prev.DefaultSubtitleStyle || next.DefaultHdrMap != prev.DefaultHdrMap {
		pd := PlayerDefaults{DefaultSubtitleStyle: next.DefaultSubtitleStyle, DefaultHdrMap: next.DefaultHdrMap}
		for _, w := range a.playerWindows() {
			_ = PlayerDefaultsEvent.Emit(w, pd)
		}
	}
	cur := agentCurrentSettings(next)
	changed := map[string]json.RawMessage{}
	for k := range patch.Settings {
		changed[k] = cur[k]
	}
	for k := range patch.Subtitle {
		changed["subtitle."+k] = cur["subtitle."+k]
	}
	for k := range patch.Hdr {
		changed["hdr."+k] = cur["hdr."+k]
	}
	return map[string]any{"changed": changed}, nil
}

/* ---------- IPTV ---------- */

func agentIptvSearchAction(s *agentServer, p map[string]any) (any, error) {
	q, _ := pStr(p, "query")
	limit := limitOf(p, 20, 100)
	return map[string]any{"channels": s.iptvFind(q, limit)}, nil
}

func (s *agentServer) iptvFind(q string, limit int) []map[string]any {
	out := []map[string]any{}
	n, isNum := strconv.Atoi(strings.TrimSpace(q))
	for _, c := range s.a.iptv().Channels() {
		if len(out) >= limit {
			break
		}
		if !(isNum == nil && c.Number == n) && !agentMatches(c.Name+" "+c.TvgName+" "+c.Group, q) {
			continue
		}
		m := map[string]any{"id": c.ID, "number": c.Number, "name": c.Name, "group": c.Group}
		if c.Now != nil {
			m["now"] = c.Now.Title
		}
		out = append(out, m)
	}
	return out
}

func agentIptvPlayAction(s *agentServer, p map[string]any) (any, error) {
	if id, ok := pStr(p, "id"); ok && id != "" {
		if _, err := s.a.IptvPlay(id, ""); err != nil {
			return nil, err
		}
	} else if n, ok := pInt(p, "number"); ok {
		if _, err := s.a.IptvPlayNumber(n); err != nil {
			return nil, err
		}
	} else if q, ok := pStr(p, "query"); ok && q != "" {
		found := s.iptvFind(q, 1)
		if len(found) == 0 {
			return nil, agentErr(http.StatusNotFound, "not_found", "no channel matches "+strconv.Quote(q))
		}
		if _, err := s.a.IptvPlay(found[0]["id"].(string), ""); err != nil {
			return nil, err
		}
	} else {
		return nil, bad("give id, number or query")
	}
	s.a.ShowPlayer()
	time.Sleep(400 * time.Millisecond)
	return agentStatus(s.a), nil
}

/* ---------- tickets & stats ---------- */

func agentTicketsAction(s *agentServer, p map[string]any) (any, error) {
	list := s.a.TicketList()
	n := min(limitOf(p, 30, 500), len(list))
	out := make([]map[string]any, 0, n)
	for _, t := range list[:n] {
		m := map[string]any{"no": t.No, "kind": t.Kind, "title": t.Title, "durationMin": math.Round(t.DurationSec / 60), "endedAt": time.UnixMilli(t.EndedAt).Format(time.RFC3339)}
		if t.Episode != "" {
			m["episode"] = t.Episode
		}
		if t.Year > 0 {
			m["year"] = t.Year
		}
		if t.OriginalTitle != "" {
			m["originalTitle"] = t.OriginalTitle
		}
		if t.Venue != "" {
			m["venue"] = t.Venue
		}
		out = append(out, m)
	}
	return map[string]any{"total": len(list), "tickets": out}, nil
}

func agentStatsAction(s *agentServer, p map[string]any) (any, error) {
	type agg struct {
		Tickets  int     `json:"tickets"`
		Movies   int     `json:"movies"`
		Episodes int     `json:"episodes"`
		Hours    float64 `json:"hours"`
	}
	only, hasYear := pInt(p, "year")
	years := map[string]*agg{}
	total := agg{}
	for _, t := range s.a.TicketList() {
		y := time.UnixMilli(t.EndedAt).Year()
		if hasYear && y != only {
			continue
		}
		k := strconv.Itoa(y)
		if years[k] == nil {
			years[k] = &agg{}
		}
		for _, a := range []*agg{years[k], &total} {
			a.Tickets++
			if t.Kind == "episode" {
				a.Episodes++
			} else {
				a.Movies++
			}
			a.Hours += t.DurationSec / 3600
		}
	}
	for _, a := range years {
		a.Hours = math.Round(a.Hours*10) / 10
	}
	total.Hours = math.Round(total.Hours*10) / 10
	return map[string]any{"byYear": years, "total": total, "historyEntries": len(s.a.store.Snapshot().History)}, nil
}

/* ---------- destructive (confirmed by the user) ---------- */

func agentClearHistoryConfirm(s *agentServer, _ map[string]any) (string, string, func() (any, error), error) {
	n := len(s.a.store.Snapshot().History)
	run := func() (any, error) {
		if err := s.a.SaveHistory([]store.HistoryEntry{}); err != nil {
			return nil, err
		}
		HistoryUpdatedEvent.Broadcast([]store.HistoryEntry{})
		return map[string]any{"cleared": n}, nil
	}
	return agentT("agent.confirm.clearHistory"), agentT("agent.confirm.clearHistoryDetail", n), run, nil
}

func agentResetConfirm(s *agentServer, p map[string]any) (string, string, func() (any, error), error) {
	scope, _ := pStr(p, "scope")
	run := func() (any, error) {
		if _, err := s.a.SettingsReset(scope); err != nil {
			return nil, err
		}
		SettingsChangedEvent.Broadcast(s.a.settingsState())
		return map[string]any{"reset": scope}, nil
	}
	return agentT("agent.confirm.reset"), agentT("agent.confirm.resetDetail", agentT("agent.scope."+scope)), run, nil
}

func agentClearIndexConfirm(s *agentServer, _ map[string]any) (string, string, func() (any, error), error) {
	run := func() (any, error) {
		s.a.SearchClearIndex()
		return map[string]any{"cleared": true}, nil
	}
	return agentT("agent.confirm.clearIndex"), agentT("agent.confirm.clearIndexDetail", s.a.SearchIndexCount()), run, nil
}

func agentRescrapeAllConfirm(s *agentServer, _ map[string]any) (string, string, func() (any, error), error) {
	run := func() (any, error) { return map[string]any{"queued": s.a.MetaRescrapeAll()}, nil }
	return agentT("agent.confirm.rescrapeAll"), agentT("agent.confirm.rescrapeAllDetail"), run, nil
}
