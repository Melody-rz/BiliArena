package main

import (
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

//go:embed web/*.html web/*.css web/*.js
var ui embed.FS

type App struct {
	random                    io.Reader
	clock                     func() time.Time
	mu                        sync.RWMutex
	arena                     arenaGame
	dataDir, runtimeID        string
	room, connectionStatus    string
	resolvedRoomID, anchorUID int64
	queuePort                 int
	group                     string

	listenersMu sync.Mutex
	listeners   map[chan struct{}]struct{}
}

func newApp(dir string) *App {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		panic(err)
	}
	a := &App{
		random:  rand.Reader,
		clock:   time.Now,
		dataDir: dir, runtimeID: hex.EncodeToString(id[:]),
		connectionStatus: "disconnected",
		listeners:        make(map[chan struct{}]struct{}),
	}
	a.loadArena()
	return a
}

// Write and sync a private file in the destination directory before replacing
// the old record. Never publish the new winner if this operation fails.
func writeJSONAtomic(path string, value any) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".arena-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(value)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4096))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF {
		return errors.New("expected a single JSON value")
	}
	return nil
}

// Each browser needs only a change notification. A slow browser will fetch
// the most recent snapshot once, without replaying all intermediate draws.
func (a *App) broadcast() {
	a.listenersMu.Lock()
	defer a.listenersMu.Unlock()
	for ch := range a.listeners {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (a *App) events(w http.ResponseWriter, r *http.Request) {
	events := make(chan struct{}, 1)
	a.listenersMu.Lock()
	a.listeners[events] = struct{}{}
	a.listenersMu.Unlock()
	defer func() {
		a.listenersMu.Lock()
		delete(a.listeners, events)
		a.listenersMu.Unlock()
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	rc := http.NewResponseController(w)
	keepAlive := time.NewTicker(15 * time.Second)
	defer keepAlive.Stop()
	data := "data: update\n\n"
	for {
		if _, err := io.WriteString(w, data); err != nil || rc.Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-keepAlive.C:
			data = ": ping\n\n"
		case <-events:
			data = "data: update\n\n"
		}
	}
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/arena", a.handleArena)
	mux.HandleFunc("GET /events", a.events)
	page := func(file string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			http.ServeFileFS(w, r, ui, "web/"+file)
		}
	}
	mux.HandleFunc("GET /{$}", page("arena.html"))
	mux.HandleFunc("GET /arena", page("arena.html"))
	mux.HandleFunc("GET /overlay", page("overlay.html"))
	mux.HandleFunc("GET /assets/{file}", func(w http.ResponseWriter, r *http.Request) {
		file := r.PathValue("file")
		if filepath.Base(file) != file || (filepath.Ext(file) != ".css" && filepath.Ext(file) != ".js") {
			http.NotFound(w, r)
			return
		}
		http.ServeFileFS(w, r, ui, "web/"+file)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !arenaLocal(r) {
			http.Error(w, "仅支持本机访问", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		mux.ServeHTTP(w, r)
	})
}

func main() {
	port := flag.Int("port", 18323, "八角笼本机端口")
	queue := flag.Int("queue-port", 18303, "BiliQueue 本机端口，0 表示离线试玩")
	data := flag.String("data", "", "设置和权重的存放目录，默认使用用户配置目录下的 BiliArena")
	group := flag.String("group", "", "侧栏粉丝群号，留空不显示")
	flag.Parse()
	if *port < 1 || *port > 65535 || *queue < 0 || *queue > 65535 || *queue == *port {
		log.Fatal("请使用不同的有效端口")
	}
	if *group != "" && !regexp.MustCompile(`^[0-9]{5,10}$`).MatchString(*group) {
		log.Fatal("群号应为 5 至 10 位数字")
	}
	if *data == "" {
		root, err := os.UserConfigDir()
		if err != nil {
			log.Fatal("请使用 -data 指定可写目录")
		}
		*data = filepath.Join(root, "BiliArena")
	}
	if err := os.MkdirAll(*data, 0700); err != nil {
		log.Fatal(err)
	}
	a := newApp(*data)
	a.queuePort, a.group = *queue, *group
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		log.Fatal(err)
	}
	if *queue != 0 {
		go a.followQueue()
	}
	fmt.Printf("八角笼控制台  http://%s/\n直播浏览器源  http://%s/overlay  (192 × 1080)\n按 Ctrl+C 退出\n", listener.Addr(), listener.Addr())
	server := &http.Server{Handler: a.routes(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	log.Fatal(server.Serve(listener))
}
