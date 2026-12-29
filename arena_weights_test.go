package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"testing"
)

func TestArenaMedalGate(t *testing.T) {
	a := arenaFixture(t)
	arenaDo(t, a, "start")
	cmd := "进笼"
	entries := []ChatMessage{
		{UID: 1}, {UID: 2, MedalLevel: 0, MedalRoomID: 123},
		{UID: 3, MedalLevel: 99, MedalRoomID: 321, MedalTargetUID: 1234},
		{UID: 4, MedalLevel: 1, MedalRoomID: 123, MedalTargetUID: 1234},
		{UID: 5, MedalLevel: 8},
		{UID: 6, MedalLevel: 1, MedalRoomID: 555},
		{UID: 7, MedalLevel: 8, MedalRoomID: 321, MedalTargetUID: 4567},
	}
	for _, m := range entries {
		m.Username = "观众"
		m.Text = cmd
		feedChat(a, m)
		feedChat(a, m)
	}
	if v := a.arenaView(); v.Unverified != len(entries) || v.TotalWeight != 0 || len(v.Players) != 0 {
		t.Fatalf("unqualified: %+v", v)
	}
	// Rejected accounts can show a valid medal and retry in the same round.
	for _, m := range []ChatMessage{
		{UID: 1, MedalRoomID: 123, MedalLevel: 1},
		{UID: 3, MedalTargetUID: 4567, MedalLevel: 2},
		{UID: 10, MedalLevel: 50, MedalRoomID: 123, MedalTargetUID: 4567},
	} {
		m.Username = "同一昵称"
		m.Text = cmd
		feedChat(a, m)
		feedChat(a, m)
	}
	if v := a.arenaView(); len(v.Players) != 3 || v.Unverified != len(entries)-2 || v.TotalWeight != 12 || v.MinMedalLevel != 1 {
		t.Fatalf("eligible: %+v", v)
	}
	for _, p := range a.arena.players {
		if p.Weight != 4 {
			t.Fatal("medal level changed odds")
		}
	}
	arenaDo(t, a, "reset")
	if a.arenaView().Unverified != 0 {
		t.Fatal("stale rejection")
	}
	if _, err := os.Stat(a.arenaLedgerPath(123)); !os.IsNotExist(err) {
		t.Fatal("canceled round credited")
	}
}

func TestArenaAllWeightedTickets(t *testing.T) {
	weights := []int{12, 9, 4, 4, 4, 4, 4, 4, 2, 1}
	players := make([]arenaPlayer, 10)
	for i, w := range weights {
		players[i] = arenaPlayer{Weight: w}
	}
	for mask := 1; mask < 1<<len(players); mask++ {
		var total int64
		pool := []int{}
		for i, p := range players {
			if mask&(1<<i) != 0 {
				pool = append(pool, i)
				total += int64(p.Weight)
			}
		}
		count := make([]int, len(players))
		for ticket := int64(0); ticket < total; ticket++ {
			s := arenaSlot(players, pool, ticket)
			if s < 0 || s >= len(pool) {
				t.Fatalf("invalid slot %d / %d", ticket, total)
			}
			count[pool[s]]++
		}
		if arenaSlot(players, pool, -1) != -1 || arenaSlot(players, pool, total) != -1 {
			t.Fatal("bad range")
		}
		for i, actual := range count {
			expected := 0
			if mask&(1<<i) != 0 {
				expected = weights[i]
			}
			if expected != actual {
				t.Fatalf("pool %d, participant %d: %d vs %d", mask, i, actual, expected)
			}
		}
	}
}

func TestArenaScoreProgression(t *testing.T) {
	s := arenaScore{}
	for step, w := range []int{4, 5, 7, 10, 14, 19, 24, 29, 34, 39, 44, 49, 54, 59, 60, 60, 60} {
		if s.weight() != w || s.Misses != min(step, 14) {
			t.Fatal(step, s)
		}
		s = s.after(false, "")
	}
	winner := s.after(true, "2026-12-29")
	if winner.weight() != 4 || winner.WonDay != "2026-12-29" || winner.after(false, "").weight() != 5 {
		t.Fatal(winner)
	}
}

func TestArenaRedrawAndRestart(t *testing.T) {
	a := arenaFixture(t)
	start := arenaLedger{Schema: ledgerSchema, Room: 123, Accounts: map[string]arenaScore{"1": {Misses: 8}, "2": {Misses: 5}, "3": {WonDay: "2024-05-01"}, "999": {Misses: 7}}}
	path := a.arenaLedgerPath(123)
	if err := writeJSONAtomic(path, start); err != nil {
		t.Fatal(err)
	}
	arenaDo(t, a, "start")
	for i := int64(1); i <= 10; i++ {
		arenaChat(a, i, "进笼")
	}
	v := a.arenaView()
	if v.TotalWeight != 85 || v.Players[0].Weight != 34 || v.Players[3].Weight != 4 {
		t.Fatal("wrong denominator")
	}
	for run := 0; run < 3; run++ {
		if run == 0 {
			arenaDo(t, a, "draw")
		} else {
			a.arena.revealAt = 0
			arenaDo(t, a, "redraw")
		}
		v = a.arenaView()
		ledger, err := a.loadArenaLedger()
		if err != nil {
			t.Fatal(err)
		}
		skip := map[int]bool{}
		for _, i := range v.Previous {
			skip[i] = true
		}
		total := int64(0)
		win := v.Order[len(v.Order)-1]
		for i, p := range v.Players {
			want := start.Accounts[p.UID]
			if !skip[i] {
				total += int64(want.weight())
				want = want.after(i == win, arenaDay(a.clock()))
			}
			if ledger.Accounts[p.UID] != want {
				t.Fatalf("redraw credited twice, %d: %v vs %v", i, ledger.Accounts[p.UID], want)
			}
		}
		if v.TotalWeight != total || ledger.Accounts["999"] != start.Accounts["999"] {
			t.Fatal("skip or nonparticipant")
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("观众")) || bytes.Contains(data, []byte("进笼")) {
		t.Fatal("name or message on disk")
	}
	b := newApp(a.dataDir)
	b.room = "123"
	b.resolvedRoomID = 123
	b.connectionStatus = "connected"
	arenaDo(t, b, "start")
	stored, err := a.loadArenaLedger()
	if err != nil {
		t.Fatal(err)
	}
	for i := int64(1); i <= 10; i++ {
		feedChat(b, ChatMessage{UID: i, Username: fmt.Sprintf("新昵称%d", i), Text: "进笼", MedalRoomID: 123, MedalLevel: 1})
		record := stored.Accounts[strconv.FormatInt(i, 10)]
		if record.WonDay == arenaDay(b.clock()) {
			if !b.arena.limited[i] || b.arena.joined[i] {
				t.Fatal("daily limit lost")
			}
		} else if !b.arena.joined[i] || b.arena.players[len(b.arena.players)-1].Weight != record.weight() {
			t.Fatal("restart lost score")
		}
	}
	if len(b.arena.players) != 9 || len(b.arena.limited) != 1 {
		t.Fatal("only the last award should count")
	}
	arenaDo(t, b, "reset")
	if after, _ := b.loadArenaLedger(); !reflect.DeepEqual(after, stored) {
		t.Fatal("reset changed stored scores")
	}
	b.room = "456"
	b.resolvedRoomID = 456
	arenaDo(t, b, "start")
	if len(b.arena.initial.Accounts) > 0 {
		t.Fatal("scores leaked across rooms")
	}
}
func TestArenaWeightsIOFailures(t *testing.T) {
	a := arenaFixture(t)
	p := a.arenaLedgerPath(123)
	if err := os.WriteFile(p, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if a.changeArena(arenaCmd(a, "start")) == nil || a.arena.open {
		t.Fatal("corrupt history overwritten")
	}
	data, _ := json.Marshal(arenaLedger{Schema: 1, Room: 123, Accounts: map[string]arenaScore{}})
	if err := os.WriteFile(p, data, 0600); err != nil {
		t.Fatal(err)
	}
	arenaDo(t, a, "start")
	arenaChat(a, 1, "进笼")
	// A file cannot act as the parent directory for a new ledger.
	a.dataDir = p
	if a.changeArena(arenaCmd(a, "draw")) == nil || !a.arena.open || len(a.arena.order) != 0 {
		t.Fatal("result committed despite failed save")
	}
	raw, _ := os.ReadFile(p)
	if !bytes.Equal(raw, data) {
		t.Fatal("history damaged")
	}
}
