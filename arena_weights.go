package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const (
	arenaMedalMin = 1
	arenaBase     = 4
	arenaCap      = 60
	maxMisses     = 14
	ledgerSchema  = 2
)

// Beijing uses UTC+8. Shifting its calendar back five hours keeps a
// broadcast crossing midnight on the same day until 05:00.
var beijing = time.FixedZone("Beijing", 8*60*60)

func arenaDay(now time.Time) string {
	return now.In(beijing).Add(-5 * time.Hour).Format(time.DateOnly)
}
func nextReset(now time.Time) int64 {
	y, m, d := now.In(beijing).Add(-5 * time.Hour).Date()
	return time.Date(y, m, d+1, 5, 0, 0, 0, beijing).UnixMilli()
}

type arenaScore struct {
	Misses int    `json:"misses"`
	WonDay string `json:"wonDay,omitempty"`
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
		return arenaLedger{Schema: ledgerSchema, Room: room, Accounts: make(map[string]arenaScore)}, nil
	}
	bad := errors.New("无法读取本房间的权重记录，已停止报名并保留原文件")
	var disk struct {
		Schema   int   `json:"schema"`
		Room     int64 `json:"roomId"`
		Accounts map[string]struct {
			Weight  int    `json:"weight"`
			WonLast bool   `json:"wonLast"`
			Misses  *int   `json:"misses"`
			WonDay  string `json:"wonDay"`
		} `json:"accounts"`
	}
	if err != nil || json.Unmarshal(b, &disk) != nil || (disk.Schema != 1 && disk.Schema != ledgerSchema) || disk.Room != room || disk.Accounts == nil {
		return arenaLedger{}, bad
	}
	ledger := arenaLedger{Schema: ledgerSchema, Room: room, Accounts: make(map[string]arenaScore, len(disk.Accounts))}
	for id, row := range disk.Accounts {
		uid, parseErr := strconv.ParseInt(id, 10, 64)
		if parseErr != nil || uid <= 0 || strconv.FormatInt(uid, 10) != id {
			return arenaLedger{}, bad
		}
		if disk.Schema == 1 {
			// v1 stored no win date or streak. Infer only points above base.
			if row.Weight < 1 || row.Weight > 12 || (row.WonLast && row.Weight > 2) {
				return arenaLedger{}, bad
			}
			ledger.Accounts[id] = arenaScore{Misses: max(0, row.Weight-arenaBase)}
			continue
		}
		if row.Misses == nil || *row.Misses < 0 || *row.Misses > maxMisses {
			return arenaLedger{}, bad
		}
		if row.WonDay != "" {
			if _, err := time.Parse(time.DateOnly, row.WonDay); err != nil || *row.Misses != 0 {
				return arenaLedger{}, bad
			}
		}
		ledger.Accounts[id] = arenaScore{Misses: *row.Misses, WonDay: row.WonDay}
	}
	return ledger, nil
}

func (s arenaScore) weight() int {
	steps := min(s.Misses, 5)
	return min(arenaCap, arenaBase+steps*(steps+1)/2+5*(s.Misses-steps))
}

func (s arenaScore) after(won bool, day string) arenaScore {
	if won {
		return arenaScore{WonDay: day}
	}
	return arenaScore{Misses: min(maxMisses, s.Misses+1)}
}

// A redraw replaces the last settlement using the immutable starting
// ledger. The host and any skipped winners do not earn or spend points.
func (g *arenaGame) settlement(day string) arenaLedger {
	next := arenaLedger{Schema: ledgerSchema, Room: g.initial.Room, Accounts: make(map[string]arenaScore, len(g.initial.Accounts)+len(g.players))}
	for id, s := range g.initial.Accounts {
		next.Accounts[id] = s
	}
	for _, i := range g.order {
		player := g.players[i]
		if !player.Host {
			next.Accounts[player.UID] = g.initial.Accounts[player.UID].after(player.UID == g.recipient, day)
		}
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
