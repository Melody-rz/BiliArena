package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStreamSnapshotAndReconnect(t *testing.T) {
	a := arenaFixture(t)
	arenaDo(t, a, "start")
	event := func(uid int64, level int, stamp int64) string {
		return fmt.Sprintf(`data: {"config":{"roomId":"123","extra":"discard-me"},"connectionStatus":"connected","resolvedRoomId":123,"anchorUid":4567,"lastMessage":{"uid":%d,"username":"测试","text":"进笼","medalLevel":%d,"medalRoomId":123,"receivedAt":%d},"loginName":"discard-me"}`+"\r\n\r\n", uid, level, stamp)
	}
	now := time.Now().UnixMilli()
	replay := event(2, 1, now)
	admitted := event(9007199254740993, 1, now)
	stream := replay + ": ping\n\n" + replay + event(3, 1, now-1000) + admitted + admitted + event(4, 0, now)
	a.readStream(strings.NewReader(stream))
	v := a.arenaView()
	if len(v.Players) != 1 || v.Players[0].UID != "9007199254740993" || v.Unverified != 1 {
		t.Fatal("incorrect snapshot handling", v)
	}
	raw, _ := json.Marshal(v)
	if strings.Contains(string(raw), "discard-me") {
		t.Fatal("unrelated settings exposed")
	}
	a.consume(snapshot{}, true)
	if a.arenaView().Connected == "connected" || !a.arenaView().Open {
		t.Fatal("disconnect lost the round")
	}
	a.readStream(strings.NewReader(replay + event(4, 1, now)))
	if v = a.arenaView(); len(v.Players) != 2 || v.Unverified != 0 || v.TotalWeight != 8 {
		t.Fatal("retry on reconnect", v)
	}
}

func TestResolvedRoomChange(t *testing.T) {
	a := arenaFixture(t)
	arenaDo(t, a, "start")
	arenaChat(a, 1, "进笼")
	pending := arenaCmd(a, "draw")
	next := snapshot{Connection: "connected", Resolved: 987, Anchor: 4567}
	next.Config.RoomID = "123"
	a.consume(next, false)
	if len(a.arenaView().Players) != 0 || a.arenaView().Open || a.changeArena(pending) == nil {
		t.Fatal("same alias carried participants into a different room")
	}
	arenaDo(t, a, "start")
	if a.arena.initial.Room != 987 {
		t.Fatal("wrong ledger")
	}
}

func TestLocalRoutes(t *testing.T) {
	a := arenaFixture(t)
	handler := a.routes()
	get := func(path, remote, host string) int {
		req := httptest.NewRequest("GET", "http://"+host+path, nil)
		req.RemoteAddr = remote
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}
	const loop = "127.0.0.1:12345"
	for _, path := range []string{"/", "/arena", "/overlay", "/assets/arena.css", "/assets/arena-stage.js", "/api/arena"} {
		if get(path, loop, loop) != 200 || get(path, "192.0.2.1:80", loop) != 403 || get(path, loop, "example.org") != 403 {
			t.Fatal("unexpected route access", path)
		}
	}
	for _, path := range []string{"/data/arena-prefs.json", "/assets/main.go", "/.git/config", "/api/debug/message"} {
		if get(path, loop, loop) != 404 {
			t.Fatal("unexpected route", path)
		}
	}
	v := a.arenaView()
	known := fmt.Sprintf("/api/arena?known=%s.%d", v.Runtime, v.Version)
	if get(known, loop, loop) != 204 {
		t.Fatal("unchanged state returned data")
	}
	arenaDo(t, a, "start")
	if get(known, loop, loop) != 200 {
		t.Fatal("changed snapshot not returned")
	}
}
