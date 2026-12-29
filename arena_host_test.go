package main

import (
	"bytes"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestDailyBoundary(t *testing.T) {
	// The machine may be set to UTC. The reset is always 05:00 Beijing.
	now := time.Date(2026, 12, 31, 15, 59, 58, 0, time.UTC)
	a := arenaFixture(t)
	a.clock = func() time.Time { return now }
	join := func() {
		feedChat(a, ChatMessage{UID: 42, Username: "测试", Text: "进笼", ReceivedAt: now.UnixMilli(), MedalLevel: 1, MedalRoomID: 123})
	}
	arenaDo(t, a, "start")
	join()
	arenaDo(t, a, "draw")
	now = now.Add(4 * time.Second)
	arenaDo(t, a, "start")
	join()
	now = time.Date(2026, 12, 31, 20, 59, 59, 999000000, time.UTC)
	join()
	v := a.arenaView()
	if v.Limited != 1 || len(v.Players) != 0 || v.Unverified != 0 || v.LimitUntil != now.UnixMilli()+1 {
		t.Fatal(v)
	}
	now = now.Add(time.Millisecond)
	join()
	v = a.arenaView()
	if v.Limited != 0 || len(v.Players) != 1 || v.Players[0].Weight != 4 || arenaDay(now) != "2027-01-01" {
		t.Fatal(v)
	}
}

func TestLegacyScores(t *testing.T) {
	a := arenaFixture(t)
	path := a.arenaLedgerPath(123)
	data := []byte(`{"schema":1,"roomId":123,"accounts":{"1":{"weight":12},"2":{"weight":9},"3":{"weight":1,"wonLast":true}}}`)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	arenaDo(t, a, "start")
	for i, w := range []int{34, 19, 4} {
		arenaChat(a, int64(i+1), "进笼")
		if a.arena.players[i].Weight != w {
			t.Fatal(a.arena.players)
		}
	}
	if raw, _ := os.ReadFile(path); !bytes.Equal(raw, data) {
		t.Fatal("modified before draw")
	}
	arenaDo(t, a, "draw")
	l, err := a.loadArenaLedger()
	if err != nil || l.Schema != 2 {
		t.Fatal(l, err)
	}
}

func hostRound(t *testing.T, a *App) {
	t.Helper()
	cmd := arenaCmd(a, "start")
	cmd.Host = true
	if err := a.changeArena(cmd); err != nil {
		t.Fatal(err)
	}
	arenaChat(a, 4567, "进笼")
	if len(a.arena.players) != 1 || a.changeArena(arenaCmd(a, "draw")) == nil {
		t.Fatal("host entered twice or drew alone")
	}
	for i := int64(1); i <= 3; i++ {
		arenaChat(a, i, "进笼")
		v := a.arenaView()
		if !v.Players[0].Host || int64(v.Players[0].Weight)*2 != v.TotalWeight {
			t.Fatal(v)
		}
	}
}

func TestHostChoice(t *testing.T) {
	a := arenaFixture(t)
	a.random = bytes.NewReader(make([]byte, 64))
	hostRound(t, a)
	arenaDo(t, a, "draw")
	choose := arenaCmd(a, "choose")
	choose.UID = "2"
	if !a.arena.pending() || a.changeArena(choose) == nil {
		t.Fatal("premature choice")
	}
	a.arena.revealAt = 0
	for _, action := range []string{"draw", "redraw", "start"} {
		if a.changeArena(arenaCmd(a, action)) == nil {
			t.Fatal("bypassed pending choice", action)
		}
	}
	for _, id := range []string{"", "host", "4567", "12", "02"} {
		bad := choose
		bad.UID = id
		if a.changeArena(bad) == nil {
			t.Fatal("invalid choice", id)
		}
	}
	path := a.arenaLedgerPath(123)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("settled before choice")
	}
	dir := a.dataDir
	a.dataDir = path
	if a.changeArena(choose) == nil || !a.arena.pending() {
		t.Fatal("failed save lost pending selection")
	}
	a.dataDir = dir
	if err := a.changeArena(choose); err != nil {
		t.Fatal(err)
	}
	if a.changeArena(choose) == nil || a.changeArena(arenaCmd(a, "redraw")) == nil {
		t.Fatal("second settlement")
	}
	l, err := a.loadArenaLedger()
	want := map[string]arenaScore{"1": {Misses: 1}, "2": {WonDay: arenaDay(a.clock())}, "3": {Misses: 1}}
	if err != nil || !reflect.DeepEqual(l.Accounts, want) || a.arenaView().Recipient != "2" || !a.arena.hostWon() {
		t.Fatal(l, err)
	}
	hostRound(t, a)
	if !a.arena.limited[2] || len(a.arena.players) != 3 {
		t.Fatal("daily limit after choice")
	}
	arenaDo(t, a, "draw")
	if !a.arena.pending() {
		t.Fatal("host cannot win again")
	}
	a.arena.revealAt = 0
	arenaDo(t, a, "reset")
	after, _ := a.loadArenaLedger()
	if !reflect.DeepEqual(l, after) {
		t.Fatal("canceled round credited")
	}
	arenaDo(t, a, "start")
	if a.arena.hasHost() {
		t.Fatal("host preference carried over")
	}
}

func TestHostRedraw(t *testing.T) {
	a := arenaFixture(t)
	// 0..11 go to the host, 12..15 to viewer 1. Force viewer, then host.
	a.random = bytes.NewReader(append([]byte{12}, make([]byte, 64)...))
	hostRound(t, a)
	arenaDo(t, a, "draw")
	if a.arena.recipient != "1" {
		t.Fatal(a.arena.recipient)
	}
	a.arena.revealAt = 0
	arenaDo(t, a, "redraw")
	a.arena.revealAt = 0
	v := a.arenaView()
	if !a.arena.pending() || v.TotalWeight != 16 || v.Players[0].Weight != 8 {
		t.Fatal(v)
	}
	if ledger, err := a.loadArenaLedger(); err != nil || len(ledger.Accounts) != 0 {
		t.Fatal("redraw must undo prior award", ledger)
	}
	choose := arenaCmd(a, "choose")
	choose.UID = "1"
	if a.changeArena(choose) == nil {
		t.Fatal("skipped viewer chosen")
	}
	choose.UID = "3"
	if err := a.changeArena(choose); err != nil {
		t.Fatal(err)
	}
	ledger, _ := a.loadArenaLedger()
	if len(ledger.Accounts) != 2 || ledger.Accounts["2"].Misses != 1 || ledger.Accounts["3"].WonDay == "" {
		t.Fatal(ledger)
	}
}

func TestHostTicketsWithUnequalWeights(t *testing.T) {
	a := arenaFixture(t)
	l := arenaLedger{Schema: ledgerSchema, Room: 123, Accounts: map[string]arenaScore{"1": {Misses: 14}, "3": {Misses: 5}}}
	if err := writeJSONAtomic(a.arenaLedgerPath(123), l); err != nil {
		t.Fatal(err)
	}
	hostRound(t, a)
	v := a.arenaView()
	var count [4]int
	for ticket := int64(0); ticket < v.TotalWeight; ticket++ {
		count[arenaSlot(v.Players, []int{0, 1, 2, 3}, ticket)]++
	}
	if count != [4]int{83, 60, 4, 19} {
		t.Fatal(count)
	}
}
