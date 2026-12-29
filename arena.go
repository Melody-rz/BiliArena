package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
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
	UID        string `json:"uid"`
	Name       string `json:"name"`
	Weight     int    `json:"weight"`
	MedalLevel int    `json:"medalLevel"`
}

type arenaGame struct {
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
	Action  string `json:"action"`
	Token   string `json:"token"`
	Keyword string `json:"keyword"`
	Effect  string `json:"effect"`
}

type arenaView struct {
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
func (g *arenaGame) accept(msg ChatMessage, anchorUID int64) bool {
	if !g.open || msg.Manual || msg.UID <= 0 || g.joined[msg.UID] ||
		msg.ReceivedAt < g.started || strings.TrimSpace(msg.Text) != g.Keyword {
		return false
	}
	name := strings.TrimSpace(msg.Username)
	if name == "" {
		return false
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
	id := strconv.FormatInt(msg.UID, 10)
	weight := g.initial.score(id).Weight
	g.total += int64(weight)
	g.players = append(g.players, arenaPlayer{UID: id, Name: name, Weight: weight, MedalLevel: msg.MedalLevel})
	g.version++
	return true
}

func (g *arenaGame) pick(now int64) error {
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
	if len(pool) == 0 {
		return errors.New("没有可抽选的报名者")
	}
	var total int64
	for _, idx := range pool {
		total += int64(g.players[idx].Weight)
	}
	if total <= 0 {
		return errors.New("报名权重异常，名单已保留")
	}
	ticket, err := rand.Int(rand.Reader, big.NewInt(total))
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
		j, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return errors.New("随机抽取失败，名单已保留")
		}
		n := int(j.Int64())
		pool[i], pool[n] = pool[n], pool[i]
	}
	g.previous, g.order = prev, pool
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
	now := time.Now().UnixMilli()
	if cmd.Token != g.token(a.runtimeID) {
		return errors.New("这一轮已更新，请查看最新结果")
	}
	if now < g.revealAt {
		return errors.New("正在揭晓，请稍等")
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
		if cmd.Action == "redraw" && (g.open || len(g.order) < 2) {
			return errors.New("本轮没有其他可重抽的人")
		}
		if err := g.pick(now); err != nil {
			return err
		}
		if err := writeJSONAtomic(a.arenaLedgerPath(g.initial.Room), g.settlement()); err != nil {
			return errors.New("本机权重保存失败，未提交本次抽选，请检查可用空间后重试")
		}
	case "reset":
		g.reset()
	default:
		return errors.New("未知操作")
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
