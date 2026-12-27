package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const agent = "tv.plex.agents.custom.kladhest.tubemeta"
const prefix = "/library/metadata/"

type obj = map[string]any
type catalog struct {
	nodes    map[string]obj
	children map[string][]obj
	status   string
}

func provider() obj {
	types := []obj{}
	for i := 2; i <= 4; i++ {
		types = append(types, obj{"type": i, "Scheme": []obj{{"scheme": agent}}})
	}
	return obj{"MediaProvider": obj{"identifier": agent, "title": "TubeMeta", "version": "0.1.0", "Types": types, "Feature": []obj{{"type": "metadata", "key": strings.TrimSuffix(prefix, "/")}, {"type": "match", "key": prefix + "matches"}}}}
}
func node(kind, id, title string) obj {
	key := prefix + id
	if kind != "episode" {
		key += "/children"
	}
	return obj{"type": kind, "key": key, "ratingKey": id, "guid": agent + "://" + kind + "/" + id, "title": title}
}
func parent(n, p obj, rel string) {
	for _, k := range []string{"Title", "RatingKey", "Guid", "Type", "Index"} {
		if x, ok := p[strings.ToLower(k[:1])+k[1:]]; ok {
			n[rel+k] = x
		}
	}
	n[rel+"Key"] = prefix + p["ratingKey"].(string)
}
func picture(n obj, field, raw string) {
	u, e := url.Parse(raw)
	if e == nil && u.Scheme == "https" && u.User == nil {
		for _, host := range []string{"ytimg.com", "ggpht.com", "googleusercontent.com"} {
			if strings.HasSuffix(u.Hostname(), "."+host) {
				n[field] = raw
				return
			}
		}
	}
}
func build(shows map[string]Show) *catalog {
	c := &catalog{map[string]obj{}, map[string][]obj{}, ""}
	for _, s := range shows {
		id := "show_" + s.ID
		show := node("show", id, s.Title)
		c.nodes[id] = show
		c.children[""] = append(c.children[""], show)
		show["summary"] = s.Summary
		show["studio"] = s.Studio
		if s.Year > 0 {
			show["year"] = s.Year
		}
		picture(show, "thumb", s.Poster)
		picture(show, "art", s.Art)
		sort.Slice(s.Episodes, func(i, j int) bool {
			a, b := s.Episodes[i], s.Episodes[j]
			if a.Season == b.Season {
				return a.Index < b.Index
			}
			return a.Season < b.Season
		})
		for _, v := range s.Episodes {
			y := strconv.Itoa(v.Season)
			sid := "season_" + s.ID + "_" + y
			season := c.nodes[sid]
			if season == nil {
				season = node("season", sid, "Season "+y)
				season["index"] = v.Season
				parent(season, show, "parent")
				c.nodes[sid] = season
				c.children[id] = append(c.children[id], season)
			}
			eid := "episode_" + s.ID + "_" + v.ID
			ep := node("episode", eid, v.Title)
			ep["index"] = v.Index
			ep["summary"] = v.Summary
			parent(ep, season, "parent")
			parent(ep, show, "grandparent")
			if v.Date != "" {
				ep["originallyAvailableAt"] = v.Date
			}
			if v.Seconds > 0 {
				ep["duration"] = 1000 * v.Seconds
			}
			picture(ep, "thumb", first(v.Thumb, "https://i.ytimg.com/vi/"+v.ID+"/hqdefault.jpg"))
			c.nodes[eid] = ep
			c.children[sid] = append(c.children[sid], ep)
		}
	}
	sort.Slice(c.children[""], func(i, j int) bool { return c.children[""][i]["title"].(string) < c.children[""][j]["title"].(string) })
	return c
}

type match struct {
	Type, Manual, IncludeChildren, Year                        int
	Index, ParentIndex                                         *int
	Title, ParentTitle, GrandparentTitle, Guid, Date, Filename string
}

var punctuation = regexp.MustCompile(`[^\pL\pN]+`)

func norm(s string) string {
	return strings.TrimSpace(punctuation.ReplaceAllString(strings.ToLower(s), " "))
}
func (c *catalog) find(q match) []obj {
	title := norm(q.Title)
	if q.Type == 3 {
		title = norm(q.ParentTitle)
	} else if q.Type == 4 {
		title = norm(q.GrandparentTitle)
	}
	var out []obj
	if strings.HasPrefix(q.Guid, agent+"://") {
		if n := c.nodes[q.Guid[strings.LastIndex(q.Guid, "/")+1:]]; n != nil && n["guid"] == q.Guid {
			return []obj{n}
		}
		return nil
	}
	if title == "" {
		return nil
	}
	for _, show := range c.children[""] {
		name := norm(show["title"].(string))
		if name != title && !(q.Manual == 1 && strings.Contains(name, title)) {
			continue
		}
		if q.Type == 2 {
			if q.Year == 0 || show["year"] == nil || show["year"] == q.Year {
				out = append(out, show)
			}
			continue
		}
		for _, season := range c.children[show["ratingKey"].(string)] {
			if q.Type == 3 && q.Index != nil && season["index"] == *q.Index {
				out = append(out, season)
			}
			if q.Type != 4 {
				continue
			}
			for _, ep := range c.children[season["ratingKey"].(string)] {
				if q.Date != "" {
					if q.Date == ep["originallyAvailableAt"] {
						out = append(out, ep)
					}
				} else if q.Index != nil && q.ParentIndex != nil && ep["index"] == *q.Index && ep["parentIndex"] == *q.ParentIndex {
					out = append(out, ep)
				}
			}
		}
	}
	if len(out) > 1 && q.Manual != 1 {
		return nil
	}
	return out
}
func (c *catalog) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	path := strings.TrimPrefix(r.URL.Path, "/tv")
	if path == "" || path == "/" {
		enc.Encode(provider())
		return
	}
	var rows []obj
	field := "Metadata"
	include := r.URL.Query().Get("includeChildren") == "1"
	if path == prefix+"matches" && r.Method == "POST" {
		var q match
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&q) != nil {
			http.Error(w, "invalid match", 400)
			return
		}
		rows = c.find(q)
		include = include || q.IncludeChildren == 1
	} else {
		id, action, _ := strings.Cut(strings.TrimPrefix(path, prefix), "/")
		n := c.nodes[id]
		if !strings.HasPrefix(path, prefix) || n == nil {
			http.NotFound(w, r)
			return
		}
		switch action {
		case "":
			rows = []obj{n}
		case "children":
			rows = c.children[id]
		case "grandchildren":
			for _, season := range c.children[id] {
				rows = append(rows, c.children[season["ratingKey"].(string)]...)
			}
		case "images":
			field = "Image"
			kind := "coverPoster"
			if n["type"] == "episode" {
				kind = "snapshot"
			}
			for k, t := range map[string]string{"thumb": kind, "art": "background"} {
				if n[k] != nil {
					rows = append(rows, obj{"type": t, "url": n[k], "alt": n["title"]})
				}
			}
		default:
			http.NotFound(w, r)
			return
		}
	}
	c.respond(w, rows, field, include)
}
func (c *catalog) respond(w http.ResponseWriter, rows []obj, field string, include bool) {
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	result := []obj{}
	for _, n := range rows {
		if include && field == "Metadata" {
			if list := c.children[n["ratingKey"].(string)]; len(list) > 0 {
				copy := obj{}
				for k, v := range n {
					copy[k] = v
				}
				copy["Children"] = obj{"size": len(list), "Metadata": list}
				n = copy
			}
		}
		result = append(result, n)
	}
	enc.Encode(obj{"MediaContainer": obj{"identifier": agent, "size": len(result), "totalSize": len(result), "offset": 0, field: result}})
}
