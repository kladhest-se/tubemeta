package main

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type youtubeClient struct {
	key    string
	client *http.Client
}
type snippet struct {
	Title, Description, ChannelTitle, ChannelID, PublishedAt string
	Thumbnails                                               map[string]struct{ URL string }
}

func (s snippet) image() string {
	for _, size := range []string{"maxres", "high", "medium", "default"} {
		if v := s.Thumbnails[size].URL; v != "" {
			return v
		}
	}
	return ""
}
func (y youtubeClient) get(ctx context.Context, endpoint string, params url.Values, dst any) bool {
	api := !strings.HasPrefix(endpoint, "https://")
	if api {
		if y.key == "" {
			return false
		}
		endpoint = "https://www.googleapis.com/youtube/v3/" + endpoint
	}
	req, e := http.NewRequestWithContext(ctx, "GET", endpoint+"?"+params.Encode(), nil)
	if e != nil {
		return false
	}
	if api {
		req.Header.Set("X-Goog-Api-Key", y.key)
	}
	res, e := y.client.Do(req)
	if e != nil {
		return false
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return false
	}
	raw := io.LimitReader(res.Body, 4<<20)
	if strings.Contains(endpoint, "/feeds/") {
		return xml.NewDecoder(raw).Decode(dst) == nil
	}
	return json.NewDecoder(raw).Decode(dst) == nil
}

var isoDuration = regexp.MustCompile(`^P(?:(\d+)D)?T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?$`)

func seconds(raw string) int {
	m := isoDuration.FindStringSubmatch(raw)
	if m == nil {
		return 0
	}
	total := 0
	for i, mult := range []int{86400, 3600, 60, 1} {
		n, _ := strconv.Atoi(m[i+1])
		total += n * mult
	}
	return total
}
func day(raw string) string {
	if len(raw) >= 10 {
		if _, e := time.Parse(time.DateOnly, raw[:10]); e == nil {
			return raw[:10]
		}
	}
	return ""
}

type resource struct {
	ID             string
	Snippet        snippet
	ContentDetails struct {
		Duration, VideoID, VideoPublishedAt string
		RelatedPlaylists                    struct{ Uploads string }
	}
	BrandingSettings struct {
		Image struct{ BannerExternalURL string }
	}
}
type items struct{ Items []resource }

func (y youtubeClient) videos(ctx context.Context, ids []string) map[string]resource {
	found := map[string]resource{}
	var list items
	if len(ids) > 0 && y.get(ctx, "videos", url.Values{"id": {strings.Join(ids, ",")}, "part": {"snippet,contentDetails"}}, &list) {
		for _, v := range list.Items {
			if video.MatchString(v.ID) && v.Snippet.Title != "" {
				found[v.ID] = v
			}
		}
	}
	return found
}
func (v resource) episode() Episode {
	return Episode{ID: v.ID, Title: v.Snippet.Title, Summary: v.Snippet.Description, Date: day(v.Snippet.PublishedAt), Thumb: v.Snippet.image(), Seconds: seconds(v.ContentDetails.Duration)}
}
func (y youtubeClient) oembed(ctx context.Context, id string) (Episode, string) {
	var o struct {
		Title  string
		Author string `json:"author_name"`
		Thumb  string `json:"thumbnail_url"`
	}
	if y.get(ctx, "https://www.youtube.com/oembed", url.Values{"format": {"json"}, "url": {"https://www.youtube.com/watch?v=" + id}}, &o) && o.Title != "" {
		return Episode{ID: id, Title: o.Title, Thumb: o.Thumb}, o.Author
	}
	return Episode{}, ""
}

var channelID = regexp.MustCompile(`^UC[A-Za-z0-9_-]{22}$`)
var playlistID = regexp.MustCompile(`^(PL|UU|OLAK5uy_|FL|RD)[A-Za-z0-9_-]{10,100}$`)

func (y youtubeClient) feed(ctx context.Context, id string) Show {
	var feed struct {
		Title   string `xml:"title"`
		Entries []struct {
			ID        string `xml:"videoId"`
			Title     string `xml:"title"`
			Published string `xml:"published"`
			Group     struct {
				Description string `xml:"description"`
			} `xml:"group"`
		} `xml:"entry"`
	}
	param := "channel_id"
	if playlistID.MatchString(id) {
		param = "playlist_id"
	} else if !channelID.MatchString(id) {
		return Show{}
	}
	if !y.get(ctx, "https://www.youtube.com/feeds/videos.xml", url.Values{param: {id}}, &feed) {
		return Show{}
	}
	s := Show{ID: id, Title: feed.Title}
	for _, v := range feed.Entries {
		if video.MatchString(v.ID) && v.Title != "" {
			s.Episodes = append(s.Episodes, Episode{ID: v.ID, Title: v.Title, Summary: v.Group.Description, Date: day(v.Published)})
		}
	}
	return s
}

// Only accept an unambiguous exact title. A playlist and its channel are distinct.
func (y youtubeClient) search(ctx context.Context, title string) string {
	var result struct {
		Items []struct {
			ID      struct{ ChannelID, PlaylistID string }
			Snippet snippet
		}
	}
	if !y.get(ctx, "search", url.Values{"part": {"snippet"}, "q": {title}, "type": {"channel,playlist"}, "maxResults": {"10"}}, &result) {
		return ""
	}
	id := ""
	for _, v := range result.Items {
		if norm(v.Snippet.Title) == norm(title) {
			candidate := first(v.ID.PlaylistID, v.ID.ChannelID)
			if id != "" && id != candidate {
				return ""
			}
			id = candidate
		}
	}
	return id
}
func (y youtubeClient) series(ctx context.Context, id string, include bool) Show {
	kind := "playlists"
	parts := "snippet"
	if channelID.MatchString(id) {
		kind = "channels"
		parts += ",contentDetails,brandingSettings"
	} else if !playlistID.MatchString(id) {
		return Show{}
	}
	var list items
	if !y.get(ctx, kind, url.Values{"id": {id}, "part": {parts}}, &list) || len(list.Items) == 0 {
		return y.feed(ctx, id)
	}
	v := list.Items[0]
	s := Show{ID: id, Title: v.Snippet.Title, Summary: v.Snippet.Description, Poster: v.Snippet.image(), Art: v.BrandingSettings.Image.BannerExternalURL, Studio: v.Snippet.ChannelTitle}
	if !include {
		return s
	}
	uploads := id
	if kind == "channels" {
		uploads = v.ContentDetails.RelatedPlaylists.Uploads
	}
	var page items
	if uploads != "" && y.get(ctx, "playlistItems", url.Values{"playlistId": {uploads}, "part": {"contentDetails"}, "maxResults": {"50"}}, &page) {
		var ids []string
		for i := len(page.Items) - 1; i >= 0; i-- {
			if key := page.Items[i].ContentDetails.VideoID; video.MatchString(key) {
				ids = append(ids, key)
			}
		}
		videos := y.videos(ctx, ids)
		for _, key := range ids {
			if item, ok := videos[key]; ok {
				s.Episodes = append(s.Episodes, item.episode())
			}
		}
	}
	if len(s.Episodes) == 0 {
		s.Episodes = y.feed(ctx, id).Episodes
	}
	return s
}
