package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Incoming messages and console actions are serialized by App.mu.
type arenaPrefs struct {
	Keyword string `json:"keyword"`
	Effect  string `json:"effect"`
}

type arenaPlayer struct {
	Host       bool   `json:"host,omitempty"`
	UID        string `json:"uid"`
	Name       string `json:"name"`
	Weight     int    `json:"weight"`
	MedalLevel int    `json:"medalLevel"`
}

type arenaGame struct {
	recipient  string
	limited    map[int64]bool
	limitUntil int64
	anchor     int64
	arenaPrefs
	version, step uint64
	round         int
	open          bool
	started       int64
	room          string
	players       []arenaPlayer
	joined        map[int64]bool
	initial       arenaLedger
	unverified    map[int64]bool
	total         int64
	// The server selects a weighted winner first, then shuffles the other
	// players for the animation. Both display modes reveal the winner last.
	order             []int
	previous          []int
	drawnAt, revealAt int64
}

type arenaAction struct {
	Host    bool   `json:"host"`
	UID     string `json:"uid"`
	Action  string `json:"action"`
	Token   string `json:"token"`
	Keyword string `json:"keyword"`
	Effect  string `json:"effect"`
}

type arenaView struct {
	Recipient  string `json:"recipient"`
	StartedAt  int64  `json:"startedAt"`
	Limited    int    `json:"limited"`
	LimitUntil int64  `json:"limitUntil"`
	arenaPrefs
	Runtime       string        `json:"runtime"`
	Version       uint64        `json:"version"`
	Token         string        `json:"token"`
	Round         int           `json:"round"`
	Open          bool          `json:"open"`
	Room          string        `json:"room"`
	Connected     string        `json:"connected"`
	Group         string        `json:"group"`
	QueuePort     int           `json:"queuePort"`
	Players       []arenaPlayer `json:"players"`
	Order         []int         `json:"order"`
	Previous      []int         `json:"previous"`
	MinMedalLevel int           `json:"minMedalLevel"`
	TotalWeight   int64         `json:"totalWeight"`
	Unverified    int           `json:"unverified"`
	DrawnAt       int64         `json:"drawnAt"`
	RevealAt      int64         `json:"revealAt"`
}

func validArenaKeyword(s string) bool {
	return s != "" && utf8.RuneCountInString(s) <= 8 && strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.IsSpace(r)
	}) < 0
}

func (a *App) loadArena() {
	pref := arenaPrefs{Keyword: "进笼", Effect: "knockout"}
	data, err := os.ReadFile(filepath.Join(a.dataDir, "arena-prefs.json"))
	if err == nil {
		var saved arenaPrefs
		if json.Unmarshal(data, &saved) == nil && validArenaKeyword(saved.Keyword) && (saved.Effect == "knockout" || saved.Effect == "spotlight") {
			pref = saved
		} else {
			log.Print("Invalid arena preferences, using defaults")
		}
	}
	a.arena = arenaGame{arenaPrefs: pref, version: 1}
}

func (a *App) arenaView() arenaView {
	a.mu.RLock()
	defer a.mu.RUnlock()
	g := &a.arena
	return arenaView{
		Recipient: g.recipient, StartedAt: g.started, Limited: len(g.limited), LimitUntil: g.limitUntil,
		arenaPrefs: g.arenaPrefs, Runtime: a.runtimeID, Version: g.version, Token: g.token(a.runtimeID),
		Round: g.round, Open: g.open, Room: a.room, Connected: a.connectionStatus, Group: a.group, QueuePort: a.queuePort,
		Players: append([]arenaPlayer{}, g.players...), Order: append([]int{}, g.order...), Previous: append([]int{}, g.previous...),
		MinMedalLevel: arenaMedalMin, TotalWeight: g.total, Unverified: len(g.unverified),
		DrawnAt: g.drawnAt, RevealAt: g.revealAt,
	}
}

func (g *arenaGame) token(runtimeID string) string {
	// A chat message does not invalidate an operator's pending click.
	return fmt.Sprintf("%s-%d", runtimeID, g.step)
}

func (g *arenaGame) reset() {
	*g = arenaGame{arenaPrefs: g.arenaPrefs, round: g.round, version: g.version, step: g.step}
}

func (g *arenaGame) checkRoom(room string) {
	if g.room != "" && g.room != room {
		g.reset()
		g.version++
		g.step++
	}
}

// The return value means visible state changed, not necessarily an admission.
func (g *arenaGame) accept(msg ChatMessage, anchorUID int64, now time.Time) bool {
	if !g.open || msg.Manual || msg.UID <= 0 || msg.UID == anchorUID || msg.UID == g.anchor || g.joined[msg.UID] ||
		msg.ReceivedAt < g.started || strings.TrimSpace(msg.Text) != g.Keyword {
		return false
	}
	name := strings.TrimSpace(msg.Username)
	if name == "" {
		return false
	}
	id := strconv.FormatInt(msg.UID, 10)
	score := g.initial.Accounts[id]
	if now.UnixMilli() >= g.limitUntil && len(g.limited) > 0 {
		clear(g.limited)
	}
	if score.WonDay != "" && score.WonDay == arenaDay(now) {
		if g.limited[msg.UID] {
			return false
		}
		g.limitUntil = nextReset(now)
		g.limited[msg.UID] = true
		return true
	}
	if !g.eligible(msg, anchorUID) {
		if g.unverified[msg.UID] {
			return false
		}
		g.unverified[msg.UID] = true
		g.version++
		return true
	}
	delete(g.unverified, msg.UID)
	g.joined[msg.UID] = true
	weight := score.weight()
	// The host gets one ticket per audience ticket. All views and the
	// actual draw use this same denominator, including after a redraw.
	if g.hasHost() {
		g.players[0].Weight += weight
		g.total += int64(weight)
	}
	g.total += int64(weight)
	g.players = append(g.players, arenaPlayer{UID: id, Name: name, Weight: weight, MedalLevel: msg.MedalLevel})
	g.version++
	return true
}

func (g *arenaGame) hasHost() bool { return len(g.players) > 0 && g.players[0].Host }
func (g *arenaGame) hostWon() bool {
	return len(g.order) > 0 && g.players[g.order[len(g.order)-1]].Host
}
func (g *arenaGame) pending() bool { return g.hostWon() && g.recipient == "" }

func (g *arenaGame) pick(now int64, random io.Reader) error {
	excluded := make(map[int]bool, len(g.previous)+1)
	prev := append([]int(nil), g.previous...)
	if len(g.order) > 0 {
		prev = append(prev, g.order[len(g.order)-1])
	}
	for _, i := range prev {
		excluded[i] = true
	}
	pool := make([]int, 0, len(g.players))
	for i := range g.players {
		if !excluded[i] {
			pool = append(pool, i)
		}
	}
	var total int64
	for _, idx := range pool {
		if !g.players[idx].Host {
			total += int64(g.players[idx].Weight)
		}
	}
	if total <= 0 {
		return errors.New("至少需要一位符合条件的观众")
	}
	if g.hasHost() {
		// Do not mutate the live roster until the replacement is durable.
		g.players = append([]arenaPlayer(nil), g.players...)
		g.players[0].Weight = int(total)
		total *= 2
	}
	ticket, err := rand.Int(random, big.NewInt(total))
	if err != nil {
		return errors.New("随机抽取失败，名单已保留")
	}
	slot := arenaSlot(g.players, pool, ticket.Int64())
	if slot < 0 {
		return errors.New("抽选权重校验失败，名单已保留")
	}
	last := len(pool) - 1
	pool[slot], pool[last] = pool[last], pool[slot]
	for i := last - 1; i > 0; i-- {
		j, err := rand.Int(random, big.NewInt(int64(i+1)))
		if err != nil {
			return errors.New("随机抽取失败，名单已保留")
		}
		n := int(j.Int64())
		pool[i], pool[n] = pool[n], pool[i]
	}
	g.previous, g.order = prev, pool
	g.recipient = ""
	if !g.hostWon() {
		g.recipient = g.players[pool[last]].UID
	}
	g.total = total
	g.open = false
	g.drawnAt, g.revealAt = now, now
	if len(pool) > 1 {
		g.revealAt += 5000
	}
	return nil
}

func (a *App) changeArena(cmd arenaAction) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	g := a.arena
	instant := a.clock()
	now := instant.UnixMilli()
	if cmd.Token != g.token(a.runtimeID) {
		return errors.New("这一轮已更新，请查看最新结果")
	}
	if now < g.revealAt {
		return errors.New("正在揭晓，请稍等")
	}
	if g.pending() && cmd.Action != "choose" && cmd.Action != "reset" {
		return errors.New("请先点选一位观众，或取消本轮")
	}
	switch cmd.Action {
	case "start":
		if g.open {
			return errors.New("已经在报名")
		}
		if a.connectionStatus != "connected" {
			return errors.New("请先连接直播间，再开始报名")
		}
		k := strings.TrimSpace(cmd.Keyword)
		if !validArenaKeyword(k) {
			return errors.New("口令需为 1 至 8 个字，不含空格")
		}
		if cmd.Effect != "knockout" && cmd.Effect != "spotlight" {
			return errors.New("请选择揭晓方式")
		}
		ledger, err := a.loadArenaLedger()
		if err != nil {
			return err
		}
		g.reset()
		g.initial = ledger
		g.limited = make(map[int64]bool)
		g.anchor = a.anchorUID
		if cmd.Host {
			if g.anchor <= 0 {
				return errors.New("尚未获取主播身份，请重连直播间再下场")
			}
			g.players = []arenaPlayer{{UID: "host", Name: "耐肘王", Host: true}}
		}
		g.unverified = make(map[int64]bool)
		g.Keyword = k
		g.Effect = cmd.Effect
		g.open = true
		g.room = a.room
		g.round++
		g.started = now
		g.joined = make(map[int64]bool)
	case "draw", "redraw":
		if cmd.Action == "draw" && !g.open {
			return errors.New("尚未开始报名或本轮已经开打")
		}
		if cmd.Action == "redraw" && (g.open || g.hostWon() || len(g.order) < 2 || (g.hasHost() && len(g.order) < 3)) {
			return errors.New("本轮没有其他可重抽的人")
		}
		if err := g.pick(now, a.random); err != nil {
			return err
		}
		if g.pending() && len(g.previous) > 0 {
			// A previous viewer result is now void. Restore it even if
			// the app closes before the host confirms a new recipient.
			if err := writeJSONAtomic(a.arenaLedgerPath(g.initial.Room), g.initial); err != nil {
				return errors.New("无法撤销上次结算，已保留原结果")
			}
		}
	case "choose":
		if !g.pending() {
			return errors.New("当前无需主播点选")
		}
		for _, i := range g.order {
			p := g.players[i]
			if !p.Host && p.UID == cmd.UID {
				g.recipient = p.UID
				break
			}
		}
		if g.recipient == "" {
			return errors.New("请从本轮有效观众中选择")
		}
	case "reset":
		g.reset()
	default:
		return errors.New("未知操作")
	}
	if (cmd.Action == "draw" || cmd.Action == "redraw" || cmd.Action == "choose") && g.recipient != "" {
		if err := writeJSONAtomic(a.arenaLedgerPath(g.initial.Room), g.settlement(arenaDay(instant))); err != nil {
			return errors.New("本机权重保存失败，未提交本次结果，请检查可用空间后重试")
		}
	}
	if g.arenaPrefs != a.arena.arenaPrefs {
		// Preferences and room-specific scores have separate files.
		if err := writeJSONAtomic(filepath.Join(a.dataDir, "arena-prefs.json"), g.arenaPrefs); err != nil {
			return errors.New("无法保存本机设置，请检查文件是否可写")
		}
	}
	g.version++
	g.step++
	a.arena = g
	return nil
}

func arenaLocal(r *http.Request) bool {
	addr, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(addr).IsLoopback() {
		return false
	}
	host := r.Host
	if h, _, e := net.SplitHostPort(r.Host); e == nil {
		host = h
	}
	if !net.ParseIP(host).IsLoopback() && host != "localhost" {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		return false
	}
	return true
}

func (a *App) handleArena(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		// A missed SSE notification must not leave an overlay on a stale
		// winner. The slow safety poll sends no roster when nothing changed.
		a.mu.RLock()
		key := fmt.Sprintf("%s.%d", a.runtimeID, a.arena.version)
		a.mu.RUnlock()
		if r.URL.Query().Get("known") == key {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	case http.MethodPost:
		mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		var cmd arenaAction
		if mt != "application/json" || decodeJSON(r, &cmd) != nil {
			writeJSON(w, 400, map[string]string{"error": "操作格式不正确"})
			return
		}
		if err := a.changeArena(cmd); err != nil {
			writeJSON(w, 409, map[string]string{"error": err.Error()})
			return
		}
		a.broadcast()
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, 200, a.arenaView())
}
