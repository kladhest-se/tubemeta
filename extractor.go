package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

//go:embed update-yt-dlp.sh
var updateScript string

//go:embed yt-dlp.asc
var signingKey string

func (s *service) startUpdates(dir string) {
	path, err := filepath.Abs(filepath.Join(dir, "tools"))
	if err != nil {
		log.Print(err)
		return
	}
	s.extractor = filepath.Join(path, "yt-dlp")
	go func() {
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			err := updateExtractor(ctx, path)
			cancel()
			delay := 24 * time.Hour
			if err != nil {
				log.Printf("yt-dlp update failed: %v; retrying in an hour", err)
				delay = time.Hour
			}
			time.Sleep(delay)
		}
	}()
}

// Never pass TubeMeta's API credentials or the user's configuration to subprocesses.
func toolEnv() []string {
	return []string{"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=/nonexistent", "LANG=C.UTF-8"}
}
func updateExtractor(ctx context.Context, path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "/bin/bash", "-c", updateScript)
	cmd.Dir = path
	cmd.Env = append(toolEnv(), "YTDLP_LIBC="+os.Getenv("YTDLP_LIBC"))
	cmd.Stdin = strings.NewReader(signingKey)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func (s *service) hasExtractor() bool {
	if s.extractor == "" {
		return false
	}
	info, err := os.Stat(s.extractor)
	return err == nil && info.Mode().IsRegular() && info.Mode()&0100 != 0
}

func (s *service) extractVideo(ctx context.Context, id string) (resource, bool) {
	if !video.MatchString(id) || !s.hasExtractor() {
		return resource{}, false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.extractor, "--ignore-config", "--no-plugin-dirs", "--no-cache-dir", "--no-playlist", "--skip-download", "--ignore-no-formats-error", "--socket-timeout", "3", "--retries", "0", "--extractor-retries", "0", "--print", "%(.{id,title,description,channel,channel_id,upload_date,thumbnail,duration})j", "--", "https://www.youtube.com/watch?v="+id)
	cmd.Env = toolEnv()
	cmd.WaitDelay = time.Second
	data, err := cmd.Output()
	var item struct {
		ID, Title, Description, Channel, Thumbnail string
		ChannelID                                  string `json:"channel_id"`
		Date                                       string `json:"upload_date"`
		Duration                                   float64
	}
	if err != nil || json.Unmarshal(data, &item) != nil || item.ID != id || item.Title == "" {
		return resource{}, false
	}
	v := resource{ID: id, Snippet: snippet{Title: item.Title, Description: item.Description, ChannelTitle: item.Channel, ChannelID: item.ChannelID}}
	if d, err := time.Parse("20060102", item.Date); err == nil {
		v.Snippet.PublishedAt = d.Format(time.DateOnly)
	}
	v.Snippet.Thumbnails = map[string]struct{ URL string }{"high": {item.Thumbnail}}
	v.ContentDetails.Duration = fmt.Sprintf("PT%dS", int(item.Duration))
	return v, true
}
