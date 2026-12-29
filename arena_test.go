package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func arenaFixture(t *testing.T) *App {
	t.Helper()
	a := newApp(t.TempDir())
	a.room = "123"
	a.resolvedRoomID = 123
	a.anchorUID = 4567
	a.connectionStatus = "connected"
	return a
}
func arenaCmd(a *App, action string) arenaAction {
	return arenaAction{Action: action, Token: a.arenaView().Token, Keyword: "进笼", Effect: "knockout"}
}
func arenaDo(t *testing.T, a *App, action string) {
	t.Helper()
	if err := a.changeArena(arenaCmd(a, action)); err != nil {
		t.Fatal(action, err)
	}
}
func arenaChat(a *App, i int64, txt string) {
	feedChat(a, ChatMessage{UID: i, Username: fmt.Sprintf("观众%d", i), Text: txt, MedalLevel: 1, MedalRoomID: 123})
}
func TestArenaRound(t *testing.T) {
	a := arenaFixture(t)
	arenaChat(a, 1, "进笼")
	if len(a.arena.players) > 0 {
		t.Fatal("early entry")
	}
	arenaDo(t, a, "start")
	if a.changeArena(arenaCmd(a, "draw")) == nil {
		t.Fatal("empty draw")
	}
	for _, bad := range []string{"排队", "取消排队", "下一位", "清空队列", "我也要进笼", "进笼!", "进笼进笼", "开打"} {
		arenaChat(a, 101, bad)
	}
	feedChat(a, ChatMessage{UID: 11, Username: "测试", Text: "进笼", Manual: true})
	feedChat(a, ChatMessage{UID: 11, Username: "过期", Text: "进笼", ReceivedAt: a.arena.started - 1})
	arenaChat(a, -1, "进笼")
	arenaChat(a, 0, "进笼")
	if len(a.arena.players) != 0 || len(a.arena.unverified) != 0 {
		t.Fatal("unexpected participant")
	}
	cmd := arenaCmd(a, "draw")
	for i := int64(1); i <= 10; i++ {
		feedChat(a, ChatMessage{UID: i, Username: "相同昵称", Text: " 进笼 ", MedalLevel: 1, MedalTargetUID: 4567})
		for k := 0; k < 20; k++ {
			arenaChat(a, i, "进笼")
		}
	}
	if len(a.arena.players) != 10 || !a.arena.open {
		t.Fatal("need 10 unique UIDs, still open")
	}
	if err := a.changeArena(cmd); err != nil {
		t.Fatal(err)
	}
	if a.changeArena(cmd) == nil {
		t.Fatal("duplicate draw")
	}
	arenaChat(a, 88, "进笼")
	v := a.arenaView()
	if len(v.Order) != 10 || len(v.Players) != 10 || v.Open || v.RevealAt-v.DrawnAt != 5000 {
		t.Fatal("did not lock 10")
	}
	if err := a.changeArena(arenaCmd(a, "redraw")); err == nil {
		t.Fatal("early redraw")
	}
	winners := map[int]bool{}
	for n := 10; n > 0; n-- {
		v = a.arenaView()
		if len(v.Order) != n {
			t.Fatal("wrong number of eligible entries")
		}
		in := map[int]bool{}
		for _, x := range v.Order {
			if x < 0 || x >= 10 || in[x] || winners[x] {
				t.Fatal("duplicate eligibility")
			}
			in[x] = true
		}
		winners[v.Order[n-1]] = true
		a.arena.revealAt = time.Now().UnixMilli() - 1
		if n > 1 {
			arenaDo(t, a, "redraw")
		}
	}
	if a.changeArena(arenaCmd(a, "redraw")) == nil || len(winners) != 10 {
		t.Fatal("must exhaust all candidates once")
	}
	arenaDo(t, a, "start")
	if len(a.arena.players) > 0 || a.arena.round != 2 {
		t.Fatal("old roster in new round")
	}
	arenaChat(a, 18, "进笼")
	arenaDo(t, a, "draw")
	if a.arena.revealAt != a.arena.drawnAt || a.arena.order[0] != 0 {
		t.Fatal("one entrant should win immediately")
	}

}

func TestArenaUnlimitedConcurrent(t *testing.T) {
	a := arenaFixture(t)
	arenaDo(t, a, "start")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := int64(1); k <= 500; k++ {
				arenaChat(a, k, "进笼")
			}
		}()
	}
	wg.Wait()
	if len(a.arena.players) != 500 || !a.arena.open || len(a.arena.order) > 0 {
		t.Fatal("limit or automatic draw")
	}
	cmd := arenaCmd(a, "draw")
	var wins atomic.Int32
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if a.changeArena(cmd) == nil {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 || len(a.arena.order) != 500 {
		t.Fatal("draw not atomic")
	}
	if !reflect.DeepEqual(a.arenaView(), a.arenaView()) {
		t.Fatal("result changed on refresh")
	}
}

func TestArenaSettingsAndRoom(t *testing.T) {
	a := arenaFixture(t)
	cmd := arenaCmd(a, "start")
	for _, s := range []string{"", "   ", "你 好", "1 2 3", "123456789", "句\n子"} {
		cmd.Keyword = s
		if a.changeArena(cmd) == nil {
			t.Fatal("bad keyword accepted", s)
		}
	}
	cmd.Effect = "spotlight"
	cmd.Keyword = "挑战"
	a.connectionStatus = "disconnected"
	if a.changeArena(cmd) == nil {
		t.Fatal("should require chat connection")
	}
	a.connectionStatus = "connected"
	if err := a.changeArena(cmd); err != nil {
		t.Fatal(err)
	}
	arenaChat(a, 777, "挑战")
	arenaChat(a, 2, "进笼")
	if len(a.arena.players) != 1 || a.arena.players[0].UID != "777" {
		t.Fatal("keyword mismatch")
	}
	b := newApp(a.dataDir)
	if b.arena.Keyword != "挑战" || b.arena.Effect != "spotlight" || b.arena.open || len(b.arena.players) > 0 {
		t.Fatal("preferences should survive but not personal data")
	}
	a.arena.checkRoom("123")
	if len(a.arena.players) != 1 {
		t.Fatal("same-room reconnect reset the roster")
	}
	a.arena.checkRoom("456")
	if a.arena.open || len(a.arena.players) > 0 {
		t.Fatal("mixed rooms")
	}
}
func TestArenaLocalControl(t *testing.T) {
	a := arenaFixture(t)
	route := a.routes()
	send := func(path, origin, payload string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18323"+path, strings.NewReader(payload))
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set("Content-Type", "application/json; charset=UTF-8")
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		route.ServeHTTP(rec, req)
		return rec
	}
	body, _ := json.Marshal(arenaCmd(a, "start"))
	origin := "http://127.0.0.1:18323"
	if send("/api/arena", "https://example.com", string(body)).Code != 403 {
		t.Fatal("cross-origin")
	}
	rec := send("/api/arena", origin, string(body))
	if rec.Code != 200 || !bytes.Contains(rec.Body.Bytes(), []byte(`"open":true`)) {
		t.Fatal(rec.Code, rec.Body.String())
	}
	if send("/api/arena", origin, string(body)).Code != 409 {
		t.Fatal("stale start")
	}
}

func feedChat(a *App, m ChatMessage) {
	if m.ReceivedAt == 0 {
		m.ReceivedAt = time.Now().UnixMilli()
	}
	a.consume(snapshot{Connection: "connected", Resolved: 123, Anchor: 4567, Message: &m}, false)
}
