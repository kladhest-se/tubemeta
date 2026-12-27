package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func put(t *testing.T, file, body string) {
	t.Helper()
	if e := os.MkdirAll(filepath.Dir(file), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(file, []byte(body), 0600); e != nil {
		t.Fatal(e)
	}
}
func TestStandalone(t *testing.T) {
	dir := t.TempDir()
	root := t.TempDir()
	cfg, _ := json.Marshal(Settings{Roots: []string{root}})
	put(t, filepath.Join(dir, "settings.json"), string(cfg))
	folder := filepath.Join(root, "Example Podcast (2025) [PLdemo]", "Season 2025")
	file := filepath.Join(folder, "Example Podcast - S2025E02 - Local title [AbCdEf12345].mkv")
	put(t, file, "")
	put(t, filepath.Join(folder, "2025-03-01 - First.mp4"), "")
	put(t, filepath.Join(folder, "2025-03-01 - First.info.json"), `{"id":"AbCdEf12346","title":"Sidecar title","duration":120,"description":"Hello","channel":"Creator"}`)
	put(t, filepath.Join(folder, "no id.webm"), "")
	put(t, filepath.Join(folder, "wrong [AbCdEf12347].mkv"), "")
	put(t, filepath.Join(folder, "wrong [AbCdEf12347].info.json"), `{"id":"AbCdEf12348"}`)
	c, e := refresh(dir)
	if e != nil {
		t.Fatal(e)
	}
	if len(c.children[""]) != 1 || c.nodes["show_PLdemo"]["title"] != "Example Podcast" || c.nodes["episode_PLdemo_AbCdEf12345"]["title"] != "Local title" || c.nodes["episode_PLdemo_AbCdEf12346"]["duration"] != 120000 || !strings.Contains(c.status, "2 videos skipped") {
		t.Fatal(c)
	}
	if e = os.Remove(file); e != nil {
		t.Fatal(e)
	}
	c, e = refresh(dir)
	if e != nil || c.nodes["episode_PLdemo_AbCdEf12345"] != nil {
		t.Fatal(c, e)
	}
	put(t, file, "")
	put(t, filepath.Join(dir, "youtube", "AbCdEf12345.json"), `{"id":"AbCdEf12345","title":"Cached"}`)
	c, e = refresh(dir)
	if e != nil || c.nodes["episode_PLdemo_AbCdEf12345"]["title"] != "Cached" || c.nodes["episode_PLdemo_AbCdEf12345"]["index"] != 2 {
		t.Fatal(c, e)
	}
}
func TestLookup(t *testing.T) {
	dir := t.TempDir()
	tool := filepath.Join(dir, "yt-dlp")
	put(t, tool, `#!/bin/sh
case "$*" in *--skip-download*"https://www.youtube.com/watch?v=AbCdEf12345") echo '{"id":"AbCdEf12345","title":"Remote"}';; *) exit 1;; esac
`)
	if err := os.Chmod(tool, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if v, e := lookupVideo("AbCdEf12345"); e != nil || v.Title != "Remote" {
		t.Fatal(v, e)
	}
	if _, e := lookupVideo("bad"); e == nil {
		t.Fatal("invalid ID accepted")
	}
}
