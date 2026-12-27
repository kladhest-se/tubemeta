package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Show struct {
	ID, Title, Summary, Poster, Art, Studio string
	Year                                    int
	Episodes                                []Episode
}
type Episode struct {
	ID, Title, Summary, Date, Thumb string
	Season, Index, Seconds          int
}
type Source struct{ URL, KeyEnv string }
type Settings struct{ PlayArr, PodArr Source }
type channel struct {
	ID, Title, DisplayTitle, Kind, Source, Overview, Description, Author, Art, Avatar string
	Videos, Episodes                                                                  []struct {
		ID, URL, Title, Summary, Description, AirDate, Date, Thumb, Art, File, LocalPath string
		Season, Episode                                                                  int
		Duration                                                                         any
	}
}

var video = regexp.MustCompile("^[A-Za-z0-9_-]{11}$")
var identity = regexp.MustCompile("^[A-Za-z0-9_-]{1,128}$")
var numbered = regexp.MustCompile("(?i)S([0-9]{1,4})E([0-9]{1,6})")

func first(args ...string) string {
	for _, v := range args {
		if v != "" {
			return v
		}
	}
	return ""
}
func youtube(raw string) *url.URL {
	u, e := url.Parse(raw)
	if e != nil {
		return nil
	}
	switch strings.ToLower(u.Hostname()) {
	case "www.youtube.com", "youtube.com", "m.youtube.com", "music.youtube.com":
		return u
	}
	return nil
}
func convert(c channel) (Show, bool) {
	id := c.ID
	items := c.Videos
	if c.Kind == "Video" {
		items = c.Episodes
	} else if c.Kind != "Creators" && c.Kind != "" {
		return Show{}, false
	}
	if u := youtube(c.Source); u != nil {
		if list := u.Query().Get("list"); list != "" {
			id = list
		} else if strings.HasPrefix(u.Path, "/channel/") {
			id = strings.Split(strings.TrimPrefix(u.Path, "/channel/"), "/")[0]
		}
	} else if c.Kind == "Video" || !strings.HasPrefix(id, "UC") {
		return Show{}, false
	}
	s := Show{ID: id, Title: first(c.DisplayTitle, c.Title), Summary: first(c.Description, c.Overview), Studio: c.Author, Poster: first(c.Avatar, c.Art)}
	if c.Avatar != "" {
		s.Art = c.Art
	}
	for _, v := range items {
		vid := v.ID
		if u := youtube(v.URL); u != nil && u.Query().Get("v") != "" {
			vid = u.Query().Get("v")
		}
		if !video.MatchString(vid) {
			continue
		}
		ep := Episode{ID: vid, Title: v.Title, Summary: first(v.Summary, v.Description), Date: first(v.Date, v.AirDate), Thumb: first(v.Thumb, v.Art), Season: v.Season, Index: v.Episode}
		if m := numbered.FindStringSubmatch(filepath.Base(first(v.File, v.LocalPath))); m != nil {
			ep.Season, _ = strconv.Atoi(m[1])
			ep.Index, _ = strconv.Atoi(m[2])
		}
		switch d := v.Duration.(type) {
		case float64:
			ep.Seconds = int(d)
		case string:
			if strings.HasSuffix(d, " min") {
				n, _ := strconv.Atoi(strings.TrimSuffix(d, " min"))
				ep.Seconds = n * 60
			}
		}
		s.Episodes = append(s.Episodes, ep)
	}
	return s, true
}
func fetch(src Source) ([]Show, error) {
	key := os.Getenv(src.KeyEnv)
	if key == "" {
		return nil, fmt.Errorf("missing API key environment variable")
	}
	req, e := http.NewRequest("GET", strings.TrimRight(src.URL, "/")+"/api/v1/library", nil)
	if e != nil {
		return nil, fmt.Errorf("invalid source")
	}
	req.Header.Set("X-Api-Key", key)
	client := http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		return nil, fmt.Errorf("connection failed, check URL and TLS trust")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	var rows []channel
	if e = json.NewDecoder(io.LimitReader(res.Body, 128<<20)).Decode(&rows); e != nil {
		return nil, fmt.Errorf("invalid library response")
	}
	out := []Show{}
	for _, c := range rows {
		if s, ok := convert(c); ok {
			out = append(out, s)
		}
	}
	return out, nil
}

// Reserve prior positions before assigning any new episode, including backfills.
func merge(old, s Show) (Show, error) {
	if !identity.MatchString(s.ID) || s.Title == "" {
		return s, fmt.Errorf("invalid series ID or title")
	}
	used := map[[2]int]string{}
	maxIndex := map[int]int{}
	byID := map[string]int{}
	s.Summary = first(s.Summary, old.Summary)
	s.Poster = first(s.Poster, old.Poster)
	s.Art = first(s.Art, old.Art)
	s.Studio = first(s.Studio, old.Studio)
	if s.Year == 0 {
		s.Year = old.Year
	}
	all := append([]Episode{}, old.Episodes...)
	for i, v := range all {
		byID[v.ID] = i
	}
	for _, v := range s.Episodes {
		if !video.MatchString(v.ID) {
			return s, fmt.Errorf("invalid video ID for %s", s.ID)
		}
		if i, ok := byID[v.ID]; ok {
			prev := all[i]
			v.Index = prev.Index
			v.Season = prev.Season
			v.Title = first(v.Title, prev.Title)
			v.Summary = first(v.Summary, prev.Summary)
			v.Date = first(v.Date, prev.Date)
			v.Thumb = first(v.Thumb, prev.Thumb)
			if v.Seconds == 0 {
				v.Seconds = prev.Seconds
			}
			all[i] = v
		} else {
			byID[v.ID] = len(all)
			all = append(all, v)
		}
	}
	for i := range all {
		v := &all[i]
		if v.Title == "" || v.Index < 0 || v.Season < 0 {
			return s, fmt.Errorf("invalid episode %s", v.ID)
		}
		date, err := time.Parse(time.DateOnly, v.Date)
		if v.Date != "" && err != nil {
			return s, fmt.Errorf("invalid date for %s", v.ID)
		}
		if v.Season == 0 {
			v.Season = date.Year()
		}
		if v.Index > 0 {
			pos := [2]int{v.Season, v.Index}
			if used[pos] != "" {
				return s, fmt.Errorf("conflicting episode positions in %s", s.ID)
			}
			used[pos] = v.ID
			maxIndex[v.Season] = max(maxIndex[v.Season], v.Index)
		}
	}
	for i := range all {
		v := &all[i]
		if v.Index == 0 {
			maxIndex[v.Season]++
			v.Index = maxIndex[v.Season]
		}
	}
	s.Episodes = all
	return s, nil
}

// Read only exported public metadata. Never pass downloader URLs or headers to Plex.
func enrich(dir string, shows map[string]Show) error {
	for _, s := range shows {
		for i := range s.Episodes {
			ep := &s.Episodes[i]
			var info struct {
				ID, Title, Description, Thumbnail string
				UploadDate                        string `json:"upload_date"`
				Duration                          float64
			}
			if e := read(filepath.Join(dir, "info", ep.ID+".info.json"), &info); e != nil {
				return fmt.Errorf("info for %s: %w", ep.ID, e)
			}
			if info.ID == "" {
				continue
			}
			if info.ID != ep.ID {
				return fmt.Errorf("sidecar ID mismatch for %s", ep.ID)
			}
			ep.Summary = first(ep.Summary, info.Description)
			ep.Thumb = first(ep.Thumb, info.Thumbnail)
			if ep.Seconds == 0 {
				ep.Seconds = int(info.Duration)
			}
			if ep.Date == "" {
				if t, e := time.Parse("20060102", info.UploadDate); e == nil {
					ep.Date = t.Format(time.DateOnly)
				}
			}
		}
	}
	return nil
}
