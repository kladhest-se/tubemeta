package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func response(body string) *http.Response {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}
}
func ask(t *testing.T, s *service, raw string) string {
	t.Helper()
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("POST", "/tv/library/metadata/matches", strings.NewReader(raw)))
	if w.Code != 200 || !json.Valid(w.Body.Bytes()) {
		t.Fatal(w.Body.String())
	}
	return w.Body.String()
}
func TestDirect(t *testing.T) {
	dir := t.TempDir()
	s, e := openService(dir, "secret")
	if e != nil {
		t.Fatal(e)
	}
	calls := 0
	s.youtube.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Host != "www.googleapis.com" || r.Header.Get("X-Goog-Api-Key") != "secret" || strings.Contains(r.URL.String(), "secret") {
			t.Fatal("key handling")
		}
		switch r.URL.Path {
		case "/youtube/v3/videos":
			return response(`{"items":[{"id":"AbCdEf12345","snippet":{"title":"First","channelId":"UCBHGZpDF2fsqPIPi0pNyuTg","channelTitle":"Pivot","description":"Example","publishedAt":"2025-01-02T00:00:00Z"},"contentDetails":{"duration":"PT1H2M3S"}}]}`), nil
		case "/youtube/v3/channels":
			return response(`{"items":[{"snippet":{"title":"Pivot","description":"Channel summary"}}]}`), nil
		}
		return nil, fmt.Errorf("unexpected request")
	})
	show := `{"type":2,"title":"Pivot","includeChildren":1,"filename":"Pivot/Pivot - S2025E07 - First [AbCdEf12345].mkv"}`
	if got := ask(t, s, show); !strings.Contains(got, "Channel summary") || !strings.Contains(got, "Season 2025") {
		t.Fatal(got)
	}
	ep := `{"type":4,"grandparentTitle":"Pivot","parentIndex":2025,"index":7}`
	if got := ask(t, s, ep); !strings.Contains(got, `"duration":3723000`) || calls != 2 {
		t.Fatal(got, calls)
	}
	s, e = openService(dir, "secret")
	if e != nil {
		t.Fatal(e)
	}
	s.youtube.client.Transport = roundTrip(func(*http.Request) (*http.Response, error) { t.Fatal("cache miss"); return nil, nil })
	if !strings.Contains(ask(t, s, show), "Pivot") {
		t.Fatal("restart")
	}
}
func TestKeylessAndQuota(t *testing.T) {
	for _, key := range []string{"", "quota-exhausted"} {
		s, e := openService(t.TempDir(), key)
		if e != nil {
			t.Fatal(e)
		}
		s.youtube.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
			if r.Host == "www.googleapis.com" {
				if key == "" {
					t.Fatal("unkeyed API call")
				}
				res := response("{}")
				res.StatusCode = 403
				return res, nil
			}
			if r.Host != "www.youtube.com" || r.Header.Get("X-Goog-Api-Key") != "" {
				t.Fatal("unexpected fallback")
			}
			if r.URL.Path == "/oembed" {
				return response(`{"title":"Public video","author_name":"Creator"}`), nil
			}
			return response(`<feed xmlns:yt="http://www.youtube.com/xml/schemas/2015"><title>My feed</title><entry><yt:videoId>AbCdEf12345</yt:videoId><title>Feed video</title><published>2025-02-02T00:00:00Z</published></entry></feed>`), nil
		})
		if got := ask(t, s, `{"type":4,"grandparentTitle":"Creator","parentIndex":1,"index":9,"filename":"folder/Title [AbCdEf12345].mp4"}`); !strings.Contains(got, "Public video") {
			t.Fatal(got)
		}
		if got := ask(t, s, `{"type":2,"title":"My feed","filename":"My feed [PL123456789012]/S01E01.mp4","includeChildren":1}`); !strings.Contains(got, "Season 2025") {
			t.Fatal(got)
		}
	}
}
func TestSearchAndBatch(t *testing.T) {
	s, e := openService(t.TempDir(), "fake")
	if e != nil {
		t.Fatal(e)
	}
	s.youtube.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/youtube/v3/search":
			return response(`{"items":[{"id":{"playlistId":"PL123456789012"},"snippet":{"title":"Series"}}]}`), nil
		case "/youtube/v3/playlists":
			return response(`{"items":[{"snippet":{"title":"Series"}}]}`), nil
		case "/youtube/v3/playlistItems":
			return response(`{"items":[{"contentDetails":{"videoId":"AbCdEf12345"}},{"contentDetails":{"videoId":"AbCdEf12346"}}]}`), nil
		case "/youtube/v3/videos":
			if r.URL.Query().Get("id") != "AbCdEf12346,AbCdEf12345" {
				t.Fatal("missing batch")
			}
			return response(`{"items":[{"id":"AbCdEf12345","snippet":{"title":"Video A","publishedAt":"2024-01-01"}},{"id":"AbCdEf12346","snippet":{"title":"Video B","publishedAt":"2025-01-01"}}]}`), nil
		}
		return nil, fmt.Errorf("unexpected request")
	})
	if got := ask(t, s, `{"type":2,"title":"Series","includeChildren":1}`); !strings.Contains(got, "Season 2024") || !strings.Contains(got, "Season 2025") {
		t.Fatal(got)
	}
}
