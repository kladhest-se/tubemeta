package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManagedVideo(t *testing.T) {
	t.Setenv("YOUTUBE_API_KEY", "private")
	for _, good := range []bool{true, false} {
		dir := t.TempDir()
		s, err := openService(dir, "private")
		if err != nil {
			t.Fatal(err)
		}
		s.extractor = filepath.Join(dir, "yt-dlp")
		id := "AbCdEf12345"
		if !good {
			id = "Wrong123456"
		}
		script := `#!/bin/sh
test -z "$YOUTUBE_API_KEY" || exit 1
echo '{"id":"` + id + `","title":"Managed","upload_date":"20250102","duration":175,"channel":"Pivot"}'
`
		if err := os.WriteFile(s.extractor, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		s.youtube.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
			if good {
				t.Fatal("unexpected fallback")
			}
			return response(`{"items":[{"id":"AbCdEf12345","snippet":{"title":"Fallback"}}]}`), nil
		})
		ep, ok := s.extractVideo(context.Background(), "AbCdEf12345")
		if ok != good || good && (ep.episode().Seconds != 175 || ep.episode().Date != "2025-01-02") {
			t.Fatal(ep)
		}
		result := ask(t, s, `{"type":4,"grandparentTitle":"Pivot","parentIndex":1,"index":1,"filename":"Pivot [AbCdEf12345].mp4"}`)
		want := "Managed"
		if !good {
			want = "Fallback"
		}
		if !strings.Contains(result, want) {
			t.Fatal(result)
		}
	}
}
