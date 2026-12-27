package main

import (
	"encoding/json"
	"flag"
	"html/template"
	"log"
	"net/http"
	"os"
	"runtime"
	"strings"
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

var dashboard = template.Must(template.New("index").Parse(`<!doctype html><meta name="viewport" content="width=device-width, initial-scale=1"><title>TubeMeta</title>
<style>body{background:#101923;color:#edf6ff;font:16px/1.6 system-ui;margin:6vh auto;max-width:900px;padding:20px}h1{letter-spacing:-.05em}h1 span,code{color:#61deda}section,details{padding:18px 24px;background:#1c2936;border-radius:12px;margin:12px 0}summary{cursor:pointer}small{color:#aec2d5}p{color:#ffd090}code{overflow-wrap:anywhere}</style>
<h1>Tube<span>Meta</span> <small> / Plex TV</small></h1>
<section>Metadata provider<br><code id="endpoint">/tv</code><script>document.getElementById('endpoint').textContent=location.origin+'/tv'</script><br><small>Use this address from Plex Media Server. Choose a hostname it can reach.</small></section>
{{if .Warning}}<p>{{.Warning}}</p>{{end}}
<small>{{.Mode}}</small><h2>{{len .Shows}} series</h2>{{range .Shows}}<details><summary>{{.title}} · <small>{{.ratingKey}}</small></summary>{{range index $.Tree .ratingKey}}<h3>{{.title}}</h3>{{range index $.Tree .ratingKey}}<div><code>{{printf "S%02dE%02d" .parentIndex .index}}</code> {{.title}}</div>{{end}}{{end}}</details>{{else}}Waiting for Plex match requests.{{end}}`))

func main() {
	dir := flag.String("data", "data", "private settings and catalog directory")
	addr := flag.String("listen", "127.0.0.1:18476", "HTTP listen address")
	flag.Parse()
	service, e := openService(*dir, strings.TrimSpace(os.Getenv("YOUTUBE_API_KEY")))
	if e != nil {
		log.Fatal(e)
	}
	if mode := os.Getenv("TUBEMETA_YTDLP"); runtime.GOOS == "linux" && (mode == "" || mode == "auto") {
		service.startUpdates(*dir)
	}
	server := http.Server{Addr: *addr, Handler: service, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	log.Printf("TubeMeta listening on %s", *addr)
	log.Fatal(server.ListenAndServe())
}
