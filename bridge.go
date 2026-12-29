package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"strconv"
	"time"
)

// Read only the chat, room and status fields of BiliQueue's /events stream.
// A snapshot also contains unrelated state. Never log, persist or proxy it.
type ChatMessage struct {
	UID            int64  `json:"uid"`
	Username       string `json:"username"`
	Text           string `json:"text"`
	ReceivedAt     int64  `json:"receivedAt"`
	Manual         bool   `json:"manual"`
	MedalLevel     int    `json:"medalLevel"`
	MedalRoomID    int64  `json:"medalRoomId"`
	MedalTargetUID int64  `json:"medalTargetUid"`
}

type snapshot struct {
	Config struct {
		RoomID string `json:"roomId"`
	} `json:"config"`
	Connection string       `json:"connectionStatus"`
	Resolved   int64        `json:"resolvedRoomId"`
	Anchor     int64        `json:"anchorUid"`
	Message    *ChatMessage `json:"lastMessage"`
}

func (a *App) consume(s snapshot, initial bool) {
	a.mu.Lock()
	status := s.Connection
	if status == "" || (status == "connected" && s.Resolved <= 0) {
		status = "disconnected"
	}
	changed := a.connectionStatus != status
	a.connectionStatus = status
	if status == "connected" {
		room := s.Config.RoomID
		if n, err := strconv.ParseInt(room, 10, 64); err != nil || n <= 0 {
			room = strconv.FormatInt(s.Resolved, 10)
		}
		// A short room ID can be reassigned. The ledger is keyed by the
		// resolved room, even when the configured number remains identical.
		if a.resolvedRoomID != s.Resolved || (a.anchorUID > 0 && s.Anchor > 0 && a.anchorUID != s.Anchor) {
			a.arena.checkRoom("")
			changed = true
		}
		if a.room != room {
			a.arena.checkRoom(room)
			changed = true
		}
		a.room, a.resolvedRoomID, a.anchorUID = room, s.Resolved, s.Anchor
		if !initial && s.Message != nil && a.arena.accept(*s.Message, s.Anchor, a.clock()) {
			changed = true
		}
	}
	if changed {
		a.arena.version++
	}
	a.mu.Unlock()
	if changed {
		a.broadcast()
	}
}

func (a *App) readStream(r io.Reader) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64<<10), 8<<20)
	first := true
	var previous ChatMessage
	for scanner.Scan() {
		raw, ok := bytes.CutPrefix(scanner.Bytes(), []byte("data:"))
		if !ok {
			continue
		}
		var s snapshot
		if json.Unmarshal(raw, &s) != nil || s.Connection == "" {
			return
		}
		// /events sends a full state on connect and on unrelated changes.
		// Do not replay the last chat on reconnect or on a gift notification.
		if s.Message != nil {
			if *s.Message == previous {
				s.Message = nil
			} else {
				previous = *s.Message
			}
		}
		a.consume(s, first)
		first = false
	}
}

type streamConn struct{ net.Conn }

func (c streamConn) Read(b []byte) (int, error) {
	// BiliQueue emits a keepalive every 20 seconds.
	if err := c.SetReadDeadline(time.Now().Add(50 * time.Second)); err != nil {
		return 0, err
	}
	return c.Conn.Read(b)
}

func (a *App) followQueue() {
	dest := fmt.Sprintf("127.0.0.1:%d", a.queuePort)
	tr := &http.Transport{
		DisableKeepAlives:     true,
		ResponseHeaderTimeout: 5 * time.Second,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			d := net.Dialer{Timeout: 3 * time.Second}
			c, err := d.DialContext(ctx, "tcp4", dest)
			if err != nil {
				return nil, err
			}
			return streamConn{c}, nil
		},
	}
	client := http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for {
		res, err := client.Get("http://" + dest + "/events")
		if err == nil {
			mt, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
			if res.StatusCode == http.StatusOK && mt == "text/event-stream" {
				a.readStream(res.Body)
			}
			res.Body.Close()
		}
		a.consume(snapshot{}, true)
		time.Sleep(2 * time.Second)
	}
}
