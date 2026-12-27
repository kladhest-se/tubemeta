package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

func read(file string, v any) error {
	data, e := os.ReadFile(file)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	return json.Unmarshal(data, v)
}
func refresh(dir string) (*catalog, error) {
	return refreshConfig(dir, filepath.Join(dir, "settings.json"), nil)
}
func refreshConfig(dir, config string, pending *[]string) (*catalog, error) {
	var cfg Settings
	if e := read(config, &cfg); e != nil {
		return nil, e
	}
	var overrides []Show
	shows := map[string]Show{}
	for file, v := range map[string]any{"catalog.json": &overrides, "cache.json": &shows} {
		if e := read(filepath.Join(dir, file), v); e != nil {
			return nil, fmt.Errorf("%s: %w", file, e)
		}
	}
	if shows == nil {
		return nil, fmt.Errorf("empty cache")
	}
	scanned, warnings, err := scanMedia(dir, cfg, pending)
	if err != nil {
		return nil, err
	}
	active := map[string]map[string]bool{}
	var data []Show
	for _, s := range scanned {
		data = append(data, s)
	}
	if len(cfg.Roots) == 0 && len(overrides) == 0 {
		warnings = append(warnings, "No media roots configured")
	}
	for _, s := range append(data, overrides...) {
		next, e := merge(shows[s.ID], s)
		if e != nil {
			return nil, e
		}
		shows[s.ID] = next
		if active[s.ID] == nil {
			active[s.ID] = map[string]bool{}
		}
		for _, ep := range s.Episodes {
			active[s.ID][ep.ID] = true
		}
	}
	if e := enrich(dir, shows); e != nil {
		return nil, e
	}
	raw, e := json.MarshalIndent(shows, "", "  ")
	if e != nil {
		return nil, e
	}
	if e = atomicFile(filepath.Join(dir, "cache.json"), raw); e != nil {
		return nil, e
	}
	visible := map[string]Show{}
	for id, ids := range active {
		show := shows[id]
		var current []Episode
		for _, ep := range show.Episodes {
			if ids[ep.ID] {
				current = append(current, ep)
			}
		}
		show.Episodes = current
		visible[id] = show
	}
	c := build(visible)
	c.status = strings.Join(warnings, " · ")
	return c, nil
}

var dashboard = template.Must(template.New("index").Parse(`<!doctype html><meta name="viewport" content="width=device-width, initial-scale=1"><title>TubeMeta</title>
<style>body{background:#101923;color:#edf6ff;font:16px/1.6 system-ui;margin:6vh auto;max-width:900px;padding:20px}h1{letter-spacing:-.05em}h1 span,code{color:#61deda}section,details{padding:18px 24px;background:#1c2936;border-radius:12px;margin:12px 0}summary{cursor:pointer}small{color:#aec2d5}p{color:#ffd090}code{overflow-wrap:anywhere}</style>
<h1>Tube<span>Meta</span> <small> / Plex TV</small></h1>
<section>Metadata provider<br><code id="endpoint">/tv</code><script>document.getElementById('endpoint').textContent=location.origin+'/tv'</script><br><small>Use this address from Plex Media Server. Choose a hostname it can reach.</small></section>
{{if .Warning}}<p>{{.Warning}}</p>{{end}}
<h2>{{len .Shows}} series</h2>{{range .Shows}}<details><summary>{{.title}} · <small>{{.ratingKey}}</small></summary>{{range index $.Tree .ratingKey}}<h3>{{.title}}</h3>{{range index $.Tree .ratingKey}}<div><code>{{printf "S%02dE%02d" .parentIndex .index}}</code> {{.title}}</div>{{end}}{{end}}</details>{{else}}Check the configured media roots and service read permissions. TubeMeta checks for updates every five minutes.{{end}}`))

func main() {
	dir := flag.String("data", "data", "private settings and catalog directory")
	addr := flag.String("listen", "127.0.0.1:18476", "HTTP listen address")
	config := flag.String("config", "", "path to library settings")
	flag.Parse()
	if *config == "" {
		*config = filepath.Join(*dir, "settings.json")
	} else if _, err := os.Stat(*config); err != nil {
		log.Fatal(err)
	}
	if e := os.MkdirAll(*dir, 0700); e != nil {
		log.Fatal(e)
	}
	var current atomic.Pointer[catalog]
	update := func() []string {
		var pending []string
		c, e := refreshConfig(*dir, *config, &pending)
		if e != nil {
			pending = nil
			log.Print(e)
			c = build(nil)
			if prev := current.Load(); prev != nil {
				*c = *prev
			}
			c.status = "Refresh failed. Check service logs."
		}
		current.Store(c)
		return pending
	}
	initial := build(nil)
	initial.status = "Scanning library"
	current.Store(initial)
	go func() {
		retry := map[string]time.Time{}
		for {
			ids := update()
			count := 0
			for _, id := range ids {
				if time.Now().Before(retry[id]) {
					continue
				}
				data, e := lookupVideo(id)
				if e == nil {
					raw, _ := json.Marshal(data)
					folder := filepath.Join(*dir, "youtube")
					if e = os.MkdirAll(folder, 0700); e == nil {
						e = atomicFile(filepath.Join(folder, id+".json"), raw)
					}
				}
				if e != nil {
					log.Printf("YouTube lookup %s failed: %v", id, e)
					retry[id] = time.Now().Add(6 * time.Hour)
				} else {
					delete(retry, id)
				}
				count++
				if count >= 8 {
					break
				}
				time.Sleep(time.Second)
			}
			if count == 0 {
				time.Sleep(5 * time.Minute)
			} else {
				time.Sleep(2 * time.Second)
			}
		}
	}()
	serve := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := current.Load()
		w.Header().Set("Cache-Control", "no-store")
		switch r.URL.Path {
		case "/":
			dashboard.Execute(w, obj{"Shows": c.children[""], "Tree": c.children, "Warning": c.status})
		case "/health":
			json.NewEncoder(w).Encode(obj{"series": len(c.children[""]), "warning": c.status})
		default:
			c.ServeHTTP(w, r)
		}
	})
	log.Printf("TubeMeta listening on %s", *addr)
	server := http.Server{Addr: *addr, Handler: serve, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	log.Fatal(server.ListenAndServe())
}
