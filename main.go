package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed web/*
var webFiles embed.FS

const maxHistory = 120

type Check struct {
	Time       time.Time `json:"time"`
	Online     bool      `json:"online"`
	StatusCode int       `json:"statusCode"`
	LatencyMS  int64     `json:"latencyMs"`
	Error      string    `json:"error,omitempty"`
}

type Monitor struct {
	ID        int64         `json:"id"`
	Name      string        `json:"name"`
	URL       string        `json:"url"`
	Interval  time.Duration `json:"interval"`
	CreatedAt time.Time     `json:"createdAt"`
	History   []Check       `json:"history"`
}

type Store struct {
	mu       sync.RWMutex
	path     string
	nextID   int64
	monitors map[int64]*Monitor
}

func NewStore(path string) *Store {
	return &Store{path: path, nextID: 1, monitors: make(map[int64]*Monitor)}
}

func (s *Store) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var items []*Monitor
	if err := json.Unmarshal(b, &items); err != nil {
		return err
	}
	for _, m := range items {
		s.monitors[m.ID] = m
		if m.ID >= s.nextID {
			s.nextID = m.ID + 1
		}
	}
	return nil
}

func (s *Store) saveLocked() error {
	items := make([]*Monitor, 0, len(s.monitors))
	for _, m := range s.monitors {
		items = append(items, m)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	b, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0755); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *Store) List() []*Monitor {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]*Monitor, 0, len(s.monitors))
	for _, m := range s.monitors {
		copyM := *m
		copyM.History = append([]Check(nil), m.History...)
		items = append(items, &copyM)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	return items
}

func (s *Store) Add(name, target string, interval time.Duration) (*Monitor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := &Monitor{ID: s.nextID, Name: name, URL: target, Interval: interval, CreatedAt: time.Now().UTC(), History: []Check{}}
	s.nextID++
	s.monitors[m.ID] = m
	return m, s.saveLocked()
}

func (s *Store) Delete(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.monitors[id]; !ok {
		return os.ErrNotExist
	}
	delete(s.monitors, id)
	return s.saveLocked()
}

func (s *Store) AddCheck(id int64, check Check) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.monitors[id]
	if !ok {
		return os.ErrNotExist
	}
	m.History = append(m.History, check)
	if len(m.History) > maxHistory {
		m.History = m.History[len(m.History)-maxHistory:]
	}
	return s.saveLocked()
}

type App struct {
	store  *Store
	client *http.Client
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/monitors", a.listMonitors)
	mux.HandleFunc("POST /api/monitors", a.createMonitor)
	mux.HandleFunc("DELETE /api/monitors/{id}", a.deleteMonitor)
	mux.HandleFunc("POST /api/monitors/{id}/check", a.checkNow)
	webRoot, err := fs.Sub(webFiles, "web")
	if err != nil {
		panic(err)
	}
	mux.Handle("/", http.FileServer(http.FS(webRoot)))
	return loggingMiddleware(mux)
}

func (a *App) listMonitors(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, a.store.List())
}

func (a *App) createMonitor(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name, URL       string
		IntervalSeconds int
	}
	if err := decodeJSON(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	input.URL = strings.TrimSpace(input.URL)
	if input.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if err := validateURL(input.URL); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if input.IntervalSeconds == 0 {
		input.IntervalSeconds = 60
	}
	if input.IntervalSeconds < 10 || input.IntervalSeconds > 86400 {
		writeError(w, http.StatusBadRequest, "interval must be between 10 and 86400 seconds")
		return
	}
	m, err := a.store.Add(input.Name, input.URL, time.Duration(input.IntervalSeconds)*time.Second)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save monitor")
		return
	}
	go a.performCheck(m.ID)
	writeJSON(w, http.StatusCreated, m)
}

func (a *App) deleteMonitor(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid monitor id")
		return
	}
	if err := a.store.Delete(id); errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, "monitor not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete monitor")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) checkNow(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid monitor id")
		return
	}
	check, err := a.performCheck(id)
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, "monitor not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not save result")
		return
	}
	writeJSON(w, http.StatusOK, check)
}

func (a *App) performCheck(id int64) (Check, error) {
	var target string
	for _, m := range a.store.List() {
		if m.ID == id {
			target = m.URL
			break
		}
	}
	if target == "" {
		return Check{}, os.ErrNotExist
	}
	start := time.Now()
	req, _ := http.NewRequest(http.MethodGet, target, nil)
	req.Header.Set("User-Agent", "LinkPulse/1.0")
	resp, err := a.client.Do(req)
	result := Check{Time: time.Now().UTC(), LatencyMS: time.Since(start).Milliseconds()}
	if err != nil {
		result.Error = err.Error()
	} else {
		result.StatusCode = resp.StatusCode
		result.Online = resp.StatusCode >= 200 && resp.StatusCode < 500
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
		resp.Body.Close()
	}
	return result, a.store.AddCheck(id, result)
}

func (a *App) monitorLoop(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	lastRun := map[int64]time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			for _, m := range a.store.List() {
				last := lastRun[m.ID]
				if len(m.History) > 0 && m.History[len(m.History)-1].Time.After(last) {
					last = m.History[len(m.History)-1].Time
				}
				if now.Sub(last) >= m.Interval {
					lastRun[m.ID] = now
					go a.performCheck(m.ID)
				}
			}
		}
	}
}

func validateURL(raw string) error {
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("enter a valid http or https URL")
	}
	return nil
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
	})
}

func main() {
	dataPath := getenv("DATA_PATH", "data/linkpulse.json")
	port := getenv("PORT", "8080")
	store := NewStore(dataPath)
	if err := store.Load(); err != nil {
		log.Fatalf("load data: %v", err)
	}
	app := &App{store: store, client: &http.Client{Timeout: 12 * time.Second}}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go app.monitorLoop(ctx)
	server := &http.Server{Addr: ":" + port, Handler: app.routes(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()
	log.Printf("LinkPulse is running at http://localhost:%s", port)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(fmt.Errorf("server: %w", err))
	}
}

func getenv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
