package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

const (
	arenaMedalMin = 1
	arenaBase     = 4
	arenaCap      = 12
)

// Only the state needed for the next draw is persistent. A room may use
// the same local application as another room without sharing its scores.
type arenaScore struct {
	Weight  int  `json:"weight"`
	WonLast bool `json:"wonLast"`
}
type arenaLedger struct {
	Schema   int                   `json:"schema"`
	Room     int64                 `json:"roomId"`
	Accounts map[string]arenaScore `json:"accounts"`
}

func (a *App) arenaLedgerPath(room int64) string {
	return filepath.Join(a.dataDir, fmt.Sprintf("arena-weights-%d.json", room))
}

func (a *App) loadArenaLedger() (arenaLedger, error) {
	room := a.resolvedRoomID
	if room <= 0 {
		room, _ = strconv.ParseInt(a.room, 10, 64)
	}
	if room <= 0 {
		return arenaLedger{}, errors.New("无法确认房间号，请重新连接直播间")
	}
	b, err := os.ReadFile(a.arenaLedgerPath(room))
	if errors.Is(err, os.ErrNotExist) {
		return arenaLedger{Schema: 1, Room: room, Accounts: make(map[string]arenaScore)}, nil
	}
	var ledger arenaLedger
	bad := errors.New("无法读取本房间的权重记录，已停止报名并保留原文件")
	if err != nil || json.Unmarshal(b, &ledger) != nil || ledger.Schema != 1 || ledger.Room != room || ledger.Accounts == nil {
		return arenaLedger{}, bad
	}
	for id, score := range ledger.Accounts {
		uid, parseErr := strconv.ParseInt(id, 10, 64)
		if parseErr != nil || uid <= 0 || strconv.FormatInt(uid, 10) != id || score.Weight < 1 || score.Weight > arenaCap || (score.WonLast && score.Weight > 2) {
			return arenaLedger{}, bad
		}
	}
	return ledger, nil
}
func (l arenaLedger) score(id string) arenaScore {
	if s, ok := l.Accounts[id]; ok {
		return s
	}
	return arenaScore{Weight: arenaBase}
}
func (s arenaScore) after(won bool) arenaScore {
	if won {
		if s.WonLast {
			return arenaScore{Weight: 1, WonLast: true}
		}
		return arenaScore{Weight: 2, WonLast: true}
	}
	return arenaScore{Weight: min(s.Weight+1, arenaCap)}
}

// Each redraw is a replacement of this round's settlement computed from
// the immutable starting ledger. Skipped winners retain their prior score.
func (g *arenaGame) settlement() arenaLedger {
	next := arenaLedger{Schema: 1, Room: g.initial.Room, Accounts: make(map[string]arenaScore, len(g.initial.Accounts)+len(g.players))}
	for id, s := range g.initial.Accounts {
		next.Accounts[id] = s
	}
	for j, i := range g.order {
		id := g.players[i].UID
		next.Accounts[id] = g.initial.score(id).after(j == len(g.order)-1)
	}
	return next
}

// Player weights are fixed at registration. A ticket is an integer in
// [0,total), so every individual point has exactly one possible value.
func arenaSlot(players []arenaPlayer, pool []int, ticket int64) int {
	if ticket < 0 {
		return -1
	}
	for k, i := range pool {
		ticket -= int64(players[i].Weight)
		if ticket < 0 {
			return k
		}
	}
	return -1
}

// A medal for a different channel, a generic wearing flag or guard rank
// alone cannot qualify. Check identifiers supplied by the chat packet.
func (g *arenaGame) eligible(msg ChatMessage, anchor int64) bool {
	if msg.MedalLevel < arenaMedalMin || g.initial.Room <= 0 {
		return false
	}
	byAnchor := msg.MedalTargetUID > 0 && anchor > 0
	if byAnchor && msg.MedalTargetUID != anchor {
		return false
	}
	byRoom := msg.MedalRoomID > 0
	if byRoom && msg.MedalRoomID != g.initial.Room && strconv.FormatInt(msg.MedalRoomID, 10) != g.room {
		return false
	}
	return byAnchor || byRoom
}
