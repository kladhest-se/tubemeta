package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Settings struct {
	Roots   []string
	YouTube bool
}
type videoInfo struct {
	ID, Title, Description, Thumbnail, Channel string
	UploadDate                                 string `json:"upload_date"`
	Duration                                   float64
}

var bracketID = regexp.MustCompile(`\[([a-zA-Z0-9_-]{11})\]`)
var yearSuffix = regexp.MustCompile(` \(([12][0-9]{3})\)$`)
var datePrefix = regexp.MustCompile(`^[12][0-9]{3}-[01][0-9]-[0-3][0-9]`)
var folderID = regexp.MustCompile(` \[([a-zA-Z0-9_-]{1,128})\]$`)

func infoFile(path string) (videoInfo, error) {
	var info videoInfo
	st, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return info, nil
	}
	if e != nil {
		return info, e
	}
	if !st.Mode().IsRegular() || st.Size() > 16<<20 {
		return info, fmt.Errorf("unsafe or oversized sidecar")
	}
	f, e := os.Open(path)
	if e != nil {
		return info, e
	}
	defer f.Close()
	e = json.NewDecoder(io.LimitReader(f, 16<<20)).Decode(&info)
	return info, e
}

// The only external request target is a fixed YouTube URL with a validated ID.
func lookupVideo(id string) (videoInfo, error) {
	var info videoInfo
	if !video.MatchString(id) {
		return info, fmt.Errorf("invalid ID")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	raw, e := exec.CommandContext(ctx, "yt-dlp", "--ignore-config", "--no-cache-dir", "--no-playlist", "--skip-download", "--dump-single-json", "--retries", "1", "--socket-timeout", "8", "--", "https://www.youtube.com/watch?v="+id).Output()
	if e != nil {
		return info, e
	}
	if json.Unmarshal(raw, &info) != nil || info.ID != id || info.Title == "" {
		return videoInfo{}, fmt.Errorf("invalid metadata")
	}
	return info, nil
}
func folderShow(folder string) Show {
	title := filepath.Base(folder)
	id := fmt.Sprintf("folder_%x", sha256.Sum256([]byte(folder)))
	if m := folderID.FindStringSubmatch(title); m != nil {
		id = m[1]
		title = strings.TrimSuffix(title, m[0])
	}
	year := 0
	if m := yearSuffix.FindStringSubmatch(title); m != nil {
		year, _ = strconv.Atoi(m[1])
		title = strings.TrimSuffix(title, m[0])
	}
	return Show{ID: id, Title: title, Year: year}
}
func episode(stem string, info videoInfo) Episode {
	title := bracketID.ReplaceAllString(stem, "")
	date := datePrefix.FindString(title)
	if _, e := time.Parse(time.DateOnly, date); e != nil {
		date = ""
	}
	title = strings.TrimPrefix(title, date)
	ep := Episode{ID: info.ID, Thumb: info.Thumbnail, Summary: info.Description, Seconds: int(info.Duration)}
	if ix := numbered.FindStringSubmatchIndex(title); ix != nil {
		ep.Season, _ = strconv.Atoi(title[ix[2]:ix[3]])
		ep.Index, _ = strconv.Atoi(title[ix[4]:ix[5]])
		title = title[ix[1]:]
	}
	if d, e := time.Parse("20060102", info.UploadDate); e == nil {
		date = d.Format(time.DateOnly)
	}
	ep.Date = date
	ep.Title = first(info.Title, strings.Trim(title, " .-_"), info.ID)
	return ep
}
func scanMedia(dir string, cfg Settings, pending *[]string) (map[string]Show, []string, error) {
	result := map[string]Show{}
	var warnings []string
	skipped, queued := 0, 0
	seen := map[string]bool{}
	if cfg.YouTube {
		if _, e := exec.LookPath("yt-dlp"); e != nil {
			warnings = append(warnings, "yt-dlp unavailable, using local metadata")
			cfg.YouTube = false
		}
	}
	for _, root := range cfg.Roots {
		if !filepath.IsAbs(root) || filepath.Clean(root) == "/" {
			return nil, nil, fmt.Errorf("use an absolute media library path")
		}
		root = filepath.Clean(root)
		st, e := os.Lstat(root)
		if e != nil || !st.IsDir() {
			return nil, nil, fmt.Errorf("cannot open media root %s", root)
		}
		e = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "@eaDir" || d.Name() == "#recycle") {
					return fs.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() || strings.HasPrefix(d.Name(), ".") {
				return nil
			}
			ext := filepath.Ext(path)
			switch strings.ToLower(ext) {
			case ".mkv", ".mp4", ".webm", ".m4v", ".mov", ".avi":
			default:
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			name, _, ok := strings.Cut(rel, string(os.PathSeparator))
			if !ok {
				skipped++
				return nil
			}
			show := folderShow(filepath.Join(root, name))
			stem := strings.TrimSuffix(d.Name(), ext)
			id := ""
			if m := bracketID.FindStringSubmatch(stem); m != nil {
				id = m[1]
			}
			info, err := infoFile(strings.TrimSuffix(path, ext) + ".info.json")
			if err != nil || (id != "" && info.ID != "" && info.ID != id) {
				skipped++
				return nil
			}
			id = first(id, info.ID)
			if !video.MatchString(id) {
				skipped++
				return nil
			}
			cache := filepath.Join(dir, "youtube", id+".json")
			if info.Title == "" {
				local, err := infoFile(filepath.Join(dir, "info", id+".info.json"))
				if err == nil && local.ID == id {
					info = local
				}
			}
			if info.Title == "" {
				saved, _ := infoFile(cache)
				if saved.ID == id {
					info = saved
				} else if cfg.YouTube {
					if !seen[id] {
						seen[id] = true
						queued++
						if pending != nil {
							*pending = append(*pending, id)
						}
					}
				}
			}
			info.ID = id
			if prev, exists := result[show.ID]; exists {
				show = prev
			}
			show.Studio = first(show.Studio, info.Channel)
			show.Episodes = append(show.Episodes, episode(stem, info))
			result[show.ID] = show
			return nil
		})
		if e != nil {
			return nil, nil, e
		}
	}
	if skipped > 0 {
		warnings = append(warnings, fmt.Sprintf("%d videos skipped, check folders, IDs and sidecars", skipped))
	}
	if queued > 0 {
		warnings = append(warnings, fmt.Sprintf("%d YouTube lookups pending or awaiting retry", queued))
	}
	return result, warnings, nil
}
