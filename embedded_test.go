package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmbedded(t *testing.T) {
	dir := t.TempDir()
	var p Embedded
	call := func(action string) string {
		r := httptest.NewRequest("POST", "/api/tubemeta?action="+action, nil)
		r.Header.Set("X-TubeMeta", "1")
		w := httptest.NewRecorder()
		p.Settings(w, r, dir)
		var x struct{ Path string }
		if json.Unmarshal(w.Body.Bytes(), &x) != nil {
			t.Fatal(w.Body.String())
		}
		return "/" + x.Path
	}
	check := func(path string, status int) {
		w := httptest.NewRecorder()
		p.Provider(w, httptest.NewRequest("GET", path+"/library/metadata/show_PLtest/children", nil), dir, func() ([]byte, error) {
			return []byte(`[{"Kind":"Video","Title":"Pivot","Source":"https://www.youtube.com/playlist?list=PLtest","Episodes":[{"URL":"https://www.youtube.com/watch?v=AbCdEf12345","Title":"Example","Date":"2025-01-02"}]}]`), nil
		})
		if w.Code != status || status == 200 && !strings.Contains(w.Body.String(), "Season 2025") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	check("/plex/tv/"+strings.Repeat("a", 48), 404)
	first := call("enable")
	check(first, 200)
	second := call("rotate")
	check(first, 404)
	check(second, 200)
	call("disable")
	check(second, 404)
}
