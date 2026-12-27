package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Embedded is scoped to one application and data directory.
type Embedded struct {
	mu      sync.Mutex
	current *catalog
	next    time.Time
}

func atomicFile(path string, data []byte) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".tubemeta-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(data)
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	return os.Rename(f.Name(), path)
}
func (p *Embedded) Settings(w http.ResponseWriter, r *http.Request, dir string) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("X-TubeMeta") != "1" || dir == "" {
		http.Error(w, "Forbidden", 403)
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	file := filepath.Join(dir, "tubemeta.token")
	data, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		http.Error(w, "Cannot read provider settings", 500)
		return
	}
	if r.Method == "POST" {
		switch r.URL.Query().Get("action") {
		case "enable", "rotate":
			buf := make([]byte, 24)
			rand.Read(buf)
			data = []byte(hex.EncodeToString(buf))
			err = atomicFile(file, data)
		case "disable":
			err = os.Remove(file)
			if os.IsNotExist(err) {
				err = nil
			}
			data = nil
		default:
			http.Error(w, "Invalid action", 400)
			return
		}
		if err != nil {
			http.Error(w, "Cannot save provider settings", 500)
			return
		}
		p.current = nil
		p.next = time.Time{}
	} else if r.Method != "GET" {
		w.WriteHeader(405)
		return
	}
	path := ""
	if len(data) == 48 {
		path = "plex/tv/" + string(data)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(obj{"path": path})
}
func (p *Embedded) serveSnapshot(dir string, snapshot func() ([]byte, error)) (*catalog, error) {
	if p.current != nil && time.Now().Before(p.next) {
		return p.current, nil
	}
	raw, e := snapshot()
	if e != nil {
		return nil, e
	}
	var rows []channel
	if e = json.Unmarshal(raw, &rows); e != nil {
		return nil, e
	}
	path := filepath.Join(dir, "tubemeta-cache.json")
	old := map[string]Show{}
	b, e := os.ReadFile(path)
	if e == nil {
		if e = json.Unmarshal(b, &old); e != nil {
			return nil, e
		}
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	if old == nil {
		old = map[string]Show{}
	}
	active := map[string]Show{}
	for _, row := range rows {
		s, ok := convert(row)
		if !ok {
			continue
		}
		next, e := merge(old[s.ID], s)
		if e != nil {
			return nil, e
		}
		old[s.ID] = next
		active[s.ID] = next
	}
	updated, e := json.Marshal(old)
	if e != nil {
		return nil, e
	}
	if string(updated) != string(b) {
		if e = atomicFile(path, updated); e != nil {
			return nil, e
		}
	}
	p.current = build(active)
	p.next = time.Now().Add(time.Minute)
	return p.current, nil
}
func (p *Embedded) Provider(w http.ResponseWriter, r *http.Request, dir string, snapshot func() ([]byte, error)) {
	w.Header().Set("Cache-Control", "no-store")
	token, tail, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/plex/tv/"), "/")
	if dir == "" || len(token) != 48 || !strings.HasPrefix(r.URL.Path, "/plex/tv/") {
		http.NotFound(w, r)
		return
	}
	p.mu.Lock()
	key, e := os.ReadFile(filepath.Join(dir, "tubemeta.token"))
	if e != nil || subtle.ConstantTimeCompare(key, []byte(token)) != 1 {
		p.mu.Unlock()
		http.NotFound(w, r)
		return
	}
	if tail == "" && r.Method == "GET" {
		p.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(provider())
		return
	}
	if !strings.HasPrefix(tail, "library/metadata/") || (r.Method != "GET" && !(r.Method == "POST" && tail == "library/metadata/matches")) {
		p.mu.Unlock()
		http.NotFound(w, r)
		return
	}
	c, e := p.serveSnapshot(dir, snapshot)
	p.mu.Unlock()
	if e != nil {
		http.Error(w, "TubeMeta catalog unavailable", 503)
		return
	}
	req := r.Clone(r.Context())
	req.URL.Path = "/" + tail
	c.ServeHTTP(w, req)
}
