package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlex(t *testing.T) {
	dir := t.TempDir()
	b, err := os.ReadFile("examples/catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "catalog.json"), b, 0600)
	c, err := refresh(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct{ path, body, want string }{
		{"/tv", "", agent},
		{"/tv/library/metadata/matches", `{"type":2,"title":"example podcast","includeChildren":1}`, "season_PLexample_2025"},
		{"/tv/library/metadata/matches", `{"type":3,"parentTitle":"Example Podcast","index":2025}`, "season_PLexample_2025"},
		{"/tv/library/metadata/matches", `{"type":4,"grandparentTitle":"Example Podcast","parentIndex":2025,"index":2}`, "Behind the scenes"},
		{"/tv/library/metadata/matches", `{"type":4,"grandparentTitle":"Example Podcast","date":"2025-03-04"}`, `"size":0`},
		{"/tv/library/metadata/show_PLexample/children", "", "Season 2025"},
		{"/tv/library/metadata/show_PLexample/grandchildren", "", `"size":2`},
		{"/tv/library/metadata/episode_PLexample_AbCdEf12345/images", "", "snapshot"},
		{"/tv/library/metadata/episode_PLexample_AbCdEf12345", "", `"duration":900000`},
	} {
		method := "GET"
		if x.body != "" {
			method = "POST"
		}
		w := httptest.NewRecorder()
		c.ServeHTTP(w, httptest.NewRequest(method, x.path, strings.NewReader(x.body)))
		if !json.Valid(w.Body.Bytes()) || !strings.Contains(w.Body.String(), x.want) {
			t.Fatal(x, w.Body.String())
		}
	}
	var buf bytes.Buffer
	if e := dashboard.Execute(&buf, obj{"Tree": c.children, "Shows": c.children[""]}); e != nil || !strings.Contains(buf.String(), "S2025E02") {
		t.Fatal(e)
	}
}
func TestSync(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TEST_KEY", "test")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "test" || r.URL.Path != "/api/v1/library" {
			t.Error("wrong request")
		}
		w.Write([]byte(`[{"Kind":"Video","Source":"https://www.youtube.com/playlist?list=PLdemo","Title":"Example","Episodes":[{"URL":"https://www.youtube.com/watch?v=AbCdEf12345","Title":"One","File":"show - S2024E07.mkv"}]},{"Kind":"Creators","ID":"UC123","Title":"Another","Videos":[{"ID":"AbCdEf12345","Title":"One"}]},{"Kind":"Audio","Title":"Ignored"}]`))
	}))
	defer srv.Close()
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"PodArr":{"URL":"`+srv.URL+`","KeyEnv":"TEST_KEY"}}`), 0600)
	for i := 0; i < 2; i++ {
		c, e := refresh(dir)
		if e != nil || len(c.children[""]) != 2 || c.nodes["episode_PLdemo_AbCdEf12345"]["index"] != 7 {
			t.Fatal(e)
		}
		srv.Close()
	}
}
func TestStable(t *testing.T) {
	a := Episode{ID: "AbCdEf12345", Title: "A"}
	b := Episode{ID: "AbCdEf12346", Title: "B"}
	s := Show{ID: "UCexample", Title: "Series", Episodes: []Episode{a}}
	old, e := merge(Show{}, s)
	if e != nil {
		t.Fatal(e)
	}
	s.Episodes = []Episode{b, a, b}
	next, e := merge(old, s)
	if e != nil || len(next.Episodes) != 2 || next.Episodes[0].ID != a.ID || next.Episodes[0].Index != 1 || next.Episodes[1].Index != 2 {
		t.Fatal(next, e)
	}
}
func TestLocalMetadata(t *testing.T) {
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "info"), 0700)
	os.WriteFile(filepath.Join(dir, "info", "AbCdEf12345.info.json"), []byte(`{"id":"AbCdEf12345","upload_date":"20250102","description":"Example","duration":12.5}`), 0600)
	items := map[string]Show{"demo": {Episodes: []Episode{{ID: "AbCdEf12345"}}}}
	if e := enrich(dir, items); e != nil {
		t.Fatal(e)
	}
	ep := items["demo"].Episodes[0]
	if ep.Summary != "Example" || ep.Date != "2025-01-02" || ep.Seconds != 12 {
		t.Fatal(ep)
	}
}
