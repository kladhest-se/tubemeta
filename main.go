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
	var cfg Settings
	var overrides []Show
	shows := map[string]Show{}
	for file, v := range map[string]any{"settings.json": &cfg, "catalog.json": &overrides, "cache.json": &shows} {
		if e := read(filepath.Join(dir, file), v); e != nil {
			return nil, fmt.Errorf("%s: %w", file, e)
		}
	}
	if shows == nil {
		return nil, fmt.Errorf("empty cache")
	}
	var warnings []string
	var data []Show
	for _, app := range []struct {
		name string
		src  Source
	}{{"PlayArr", cfg.PlayArr}, {"PodArr", cfg.PodArr}} {
		if app.src.URL == "" {
			continue
		}
		list, e := fetch(app.src)
		if e != nil {
			warnings = append(warnings, app.name+" "+e.Error())
			continue
		}
		data = append(data, list...)
	}
	for _, s := range append(data, overrides...) {
		next, e := merge(shows[s.ID], s)
		if e != nil {
			return nil, e
		}
		shows[s.ID] = next
	}
	if e := enrich(dir, shows); e != nil {
		return nil, e
	}
	raw, e := json.MarshalIndent(shows, "", "  ")
	if e != nil {
		return nil, e
	}
	tmp, e := os.CreateTemp(dir, ".tube-*")
	if e != nil {
		return nil, e
	}
	defer os.Remove(tmp.Name())
	_, e = tmp.Write(raw)
	closeErr := tmp.Close()
	if e != nil {
		return nil, e
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if e = os.Rename(tmp.Name(), filepath.Join(dir, "cache.json")); e != nil {
		return nil, e
	}
	c := build(shows)
	c.status = strings.Join(warnings, " · ")
	return c, nil
}

var dashboard = template.Must(template.New("index").Parse(`<!doctype html><meta name="viewport" content="width=device-width, initial-scale=1"><title>TubeMeta</title>
<style>body{background:#101923;color:#edf6ff;font:16px/1.6 system-ui;margin:6vh auto;max-width:900px;padding:20px}h1{letter-spacing:-.05em}h1 span,code{color:#61deda}section,details{padding:18px 24px;background:#1c2936;border-radius:12px;margin:12px 0}summary{cursor:pointer}small{color:#aec2d5}p{color:#ffd090}code{overflow-wrap:anywhere}</style>
<h1>Tube<span>Meta</span> <small> / Plex TV</small></h1>
<section>Metadata provider<br><code id="endpoint">/tv</code><script>document.getElementById('endpoint').textContent=location.origin+'/tv'</script><br><small>Use this address from Plex Media Server. Choose a hostname it can reach.</small></section>
{{if .Warning}}<p>{{.Warning}}</p>{{end}}
<h2>{{len .Shows}} series</h2>{{range .Shows}}<details><summary>{{.title}} · <small>{{.ratingKey}}</small></summary>{{range index $.Tree .ratingKey}}<h3>{{.title}}</h3>{{range index $.Tree .ratingKey}}<div><code>{{printf "S%02dE%02d" .parentIndex .index}}</code> {{.title}}</div>{{end}}{{end}}</details>{{else}}Set up settings.json or catalog.json in the data directory. TubeMeta checks for updates every five minutes.{{end}}`))

func main() {
	dir := flag.String("data", "data", "private settings and catalog directory")
	addr := flag.String("listen", "127.0.0.1:18476", "HTTP listen address")
	flag.Parse()
	if e := os.MkdirAll(*dir, 0700); e != nil {
		log.Fatal(e)
	}
	var current atomic.Pointer[catalog]
	update := func() {
		c, e := refresh(*dir)
		if e != nil {
			log.Print(e)
			c = build(nil)
			if prev := current.Load(); prev != nil {
				*c = *prev
			}
			c.status = "Refresh failed. Check service logs."
		}
		current.Store(c)
	}
	current.Store(build(nil))
	go func() {
		for {
			update()
			time.Sleep(5 * time.Minute)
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
