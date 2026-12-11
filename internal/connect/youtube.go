package connect

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// YouTube (Data API v3) through the existing Google connector. Google refuses password
// sign-in inside embedded browsers, so this is how Argus reaches the user's YouTube: the
// connector signs in through the user's own browser (loopback + PKCE) and these tools use
// the token. The scopes are asked for on first use (OnDemand), so connecting Google for
// Gmail never asks for YouTube. Reads need youtube.readonly; liking, subscribing and adding
// to a playlist need youtube (manage), and always show an approval card.
var youtubeAPI = "https://www.googleapis.com/youtube/v3"

const (
	scopeYouTubeRead   = gScope + "youtube.readonly"
	scopeYouTubeManage = gScope + "youtube"
)

const ytWatch = "https://www.youtube.com/watch?v="

var (
	ytIDRe      = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	ytChannelRe = regexp.MustCompile(`^UC[A-Za-z0-9_-]{22}$`)
	ytListRe    = regexp.MustCompile(`^[A-Za-z0-9_-]{2,64}$`)
	ytHandleRe  = regexp.MustCompile(`^@[A-Za-z0-9._-]{3,100}$`)
)

// videoID reads a video id from an id or a YouTube link (watch?v=, youtu.be/, shorts/,
// embed/, live/, m. and music. hosts). "" when it isn't one.
func videoID(s string) string {
	s = strings.TrimSpace(s)
	if ytIDRe.MatchString(s) {
		return s
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	var id string
	switch host {
	case "youtu.be":
		id = strings.SplitN(strings.Trim(u.Path, "/"), "/", 2)[0]
	case "youtube.com", "m.youtube.com", "music.youtube.com", "youtube-nocookie.com":
		if u.Path == "/watch" {
			id = u.Query().Get("v")
		} else if p := strings.Split(strings.Trim(u.Path, "/"), "/"); len(p) >= 2 && (p[0] == "shorts" || p[0] == "embed" || p[0] == "live" || p[0] == "v") {
			id = p[1]
		}
	}
	if ytIDRe.MatchString(id) {
		return id
	}
	return ""
}

// playlistID reads a playlist id from an id or a link with ?list=.
func playlistID(s string) string {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "list=") {
		if !strings.Contains(s, "://") {
			s = "https://" + s
		}
		if u, err := url.Parse(s); err == nil {
			s = u.Query().Get("list")
		}
	}
	if ytListRe.MatchString(s) {
		return s
	}
	return ""
}

// ytItem is the part of a channel, video, playlist or subscription the tools print.
type ytItem struct {
	ID      any `json:"id"` // a string, or {videoId|channelId|playlistId} from search
	Snippet struct {
		Title, ChannelTitle, PublishedAt, CustomURL, ChannelID, PlaylistID string
		ResourceID                                                         struct{ VideoID, ChannelID string } `json:"resourceId"`
	} `json:"snippet"`
	Statistics struct {
		SubscriberCount, VideoCount, ViewCount, LikeCount string
		HiddenSubscriberCount                             bool
	} `json:"statistics"`
	ContentDetails struct {
		ItemCount int
		Duration  string
	} `json:"contentDetails"`
}

type ytList struct {
	Items         []ytItem `json:"items"`
	NextPageToken string   `json:"nextPageToken"`
}

func (it ytItem) id(key string) string {
	switch v := it.ID.(type) {
	case string:
		return v
	case map[string]any:
		s, _ := v[key].(string)
		return s
	}
	return ""
}

func day(ts string) string {
	if len(ts) >= 10 {
		return ts[:10]
	}
	return ts
}

// channelID resolves a channel id, a @handle or a youtube.com/channel/ or /@ link.
func (c *call) channelID(s string) (string, error) {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "youtube.com/") {
		raw := s
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		if u, err := url.Parse(raw); err == nil {
			p := strings.Split(strings.Trim(u.Path, "/"), "/")
			switch {
			case len(p) >= 2 && p[0] == "channel":
				s = p[1]
			case len(p) >= 1 && strings.HasPrefix(p[0], "@"):
				s = p[0]
			}
		}
	}
	if ytChannelRe.MatchString(s) {
		return s, nil
	}
	if !strings.HasPrefix(s, "@") && ytHandleRe.MatchString("@"+s) {
		s = "@" + s
	}
	if !ytHandleRe.MatchString(s) {
		return "", errors.New("give a channel id (UC…), a @handle or a channel link")
	}
	var r ytList
	if err := c.get(youtubeAPI+"/channels?part=id&forHandle="+q(s), &r); err != nil {
		return "", err
	}
	if len(r.Items) == 0 {
		return "", fmt.Errorf("no YouTube channel has the handle %s", s)
	}
	return r.Items[0].id(""), nil
}

func ytListOut(items []ytItem, empty string, line func(ytItem) string) string {
	if len(items) == 0 {
		return empty
	}
	var b strings.Builder
	for _, it := range items {
		if l := line(it); l != "" {
			b.WriteString(l + "\n")
		}
	}
	return b.String()
}

func videoLine(it ytItem, id string) string {
	l := it.Snippet.Title
	if it.Snippet.ChannelTitle != "" {
		l += " · " + it.Snippet.ChannelTitle
	}
	if d := day(it.Snippet.PublishedAt); d != "" {
		l += " · " + d
	}
	return l + " [" + id + "] " + ytWatch + id
}

func youtubeTools() []*Tool {
	read := []string{scopeYouTubeRead}
	manage := []string{scopeYouTubeManage}
	return []*Tool{
		{Name: "youtube_channel", Group: "youtube", Risk: Read, Scopes: read, OnDemand: true,
			Desc: "The user's own YouTube channel: name, handle, id, subscribers, videos, views and link. Use it to check which YouTube account is connected.",
			Run: func(c *call) (string, error) {
				var r ytList
				if err := c.get(youtubeAPI+"/channels?part=snippet,statistics&mine=true", &r); err != nil {
					return "", err
				}
				if len(r.Items) == 0 {
					return "This Google account has no YouTube channel yet (it can still watch, like and subscribe once it has one: youtube.com › Create a channel).", nil
				}
				it := r.Items[0]
				subs := it.Statistics.SubscriberCount + " subscribers"
				if it.Statistics.HiddenSubscriberCount {
					subs = "subscriber count hidden"
				}
				return fmt.Sprintf("%s %s [%s] · %s · %s videos · %s views · https://www.youtube.com/channel/%s",
					it.Snippet.Title, it.Snippet.CustomURL, it.id(""), subs, it.Statistics.VideoCount, it.Statistics.ViewCount, it.id("")), nil
			}},
		{Name: "youtube_subscriptions", Group: "youtube", Risk: Read, Scopes: read, OnDemand: true,
			Desc:  "List the channels the user subscribes to on YouTube (name, channel id, link), alphabetically.",
			Props: map[string]any{"limit": num("How many (default 25, up to 50)")},
			Run: func(c *call) (string, error) {
				var r ytList
				if err := c.get(fmt.Sprintf("%s/subscriptions?part=snippet&mine=true&order=alphabetical&maxResults=%d", youtubeAPI, c.a.i("limit", 25, 1, 50)), &r); err != nil {
					return "", err
				}
				return ytListOut(r.Items, "No subscriptions on this YouTube account.", func(it ytItem) string {
					id := it.Snippet.ResourceID.ChannelID
					return it.Snippet.Title + " [" + id + "] https://www.youtube.com/channel/" + id
				}), nil
			}},
		{Name: "youtube_playlists", Group: "youtube", Risk: Read, Scopes: read, OnDemand: true,
			Desc:  "Without playlist: list the user's own YouTube playlists (name, video count, id). With playlist (an id or a link with list=): the videos in it, in order.",
			Props: map[string]any{"playlist": str("Optional playlist id or link"), "limit": num("How many (default 25, up to 50)")},
			Run: func(c *call) (string, error) {
				n := c.a.i("limit", 25, 1, 50)
				if raw := c.a.s("playlist"); raw != "" {
					id := playlistID(raw)
					if id == "" {
						return "", errors.New("that isn't a playlist id or a link with list=")
					}
					var r ytList
					if err := c.get(fmt.Sprintf("%s/playlistItems?part=snippet&playlistId=%s&maxResults=%d", youtubeAPI, q(id), n), &r); err != nil {
						return "", err
					}
					return ytListOut(r.Items, "That playlist is empty.", func(it ytItem) string {
						v := it.Snippet.ResourceID.VideoID
						if v == "" {
							return ""
						}
						return videoLine(it, v)
					}), nil
				}
				var r ytList
				if err := c.get(fmt.Sprintf("%s/playlists?part=snippet,contentDetails&mine=true&maxResults=%d", youtubeAPI, n), &r); err != nil {
					return "", err
				}
				return ytListOut(r.Items, "No playlists on this YouTube account.", func(it ytItem) string {
					id := it.id("")
					return fmt.Sprintf("%s · %d videos [%s] https://www.youtube.com/playlist?list=%s", it.Snippet.Title, it.ContentDetails.ItemCount, id, id)
				}), nil
			}},
		{Name: "youtube_liked", Group: "youtube", Risk: Read, Scopes: read, OnDemand: true,
			Desc:  "List the videos the user liked on YouTube, newest first.",
			Props: map[string]any{"limit": num("How many (default 25, up to 50)")},
			Run: func(c *call) (string, error) {
				var r ytList
				if err := c.get(fmt.Sprintf("%s/videos?part=snippet&myRating=like&maxResults=%d", youtubeAPI, c.a.i("limit", 25, 1, 50)), &r); err != nil {
					return "", err
				}
				return ytListOut(r.Items, "No liked videos on this YouTube account.", func(it ytItem) string { return videoLine(it, it.id("")) }), nil
			}},
		{Name: "youtube_search", Group: "youtube", Risk: Read, Scopes: read, OnDemand: true,
			Desc:     "Search YouTube videos as the user (title, channel, date, id, link).",
			Props:    map[string]any{"query": str("What to search for"), "limit": num("How many (default 10, up to 25)")},
			Required: []string{"query"},
			Run: func(c *call) (string, error) {
				qs := c.a.s("query")
				if qs == "" {
					return "", errors.New("query is empty")
				}
				var r ytList
				if err := c.get(fmt.Sprintf("%s/search?part=snippet&type=video&q=%s&maxResults=%d", youtubeAPI, q(qs), c.a.i("limit", 10, 1, 25)), &r); err != nil {
					return "", err
				}
				return ytListOut(r.Items, "No videos found for "+qs+".", func(it ytItem) string {
					id := it.id("videoId")
					if id == "" {
						return ""
					}
					return videoLine(it, id)
				}), nil
			}},
		{Name: "youtube_rate", Group: "youtube", Risk: Write, Scopes: manage, OnDemand: true,
			Desc:     "Like or dislike a YouTube video as the user, or remove their rating (none). Asks the user first.",
			Props:    map[string]any{"video": str("Video id or link"), "rating": enum("like, dislike or none", "like", "dislike", "none")},
			Required: []string{"video", "rating"},
			Ask: func(a args) (string, string) {
				verb := map[string]string{"like": "Like", "dislike": "Dislike", "none": "Remove your rating from"}[a.s("rating")]
				if verb == "" {
					verb = "Rate"
				}
				return verb + " this YouTube video?", a.s("video")
			},
			Run: func(c *call) (string, error) {
				id, rating := videoID(c.a.s("video")), c.a.s("rating")
				if id == "" {
					return "", errors.New("that isn't a YouTube video id or link")
				}
				if rating != "like" && rating != "dislike" && rating != "none" {
					return "", errors.New("rating must be like, dislike or none")
				}
				if err := c.json("POST", youtubeAPI+"/videos/rate?id="+q(id)+"&rating="+rating, nil, nil); err != nil {
					return "", err
				}
				if rating == "none" {
					return "Removed the rating from " + ytWatch + id + ".", nil
				}
				return "Rated " + ytWatch + id + " as " + rating + ".", nil
			}},
		{Name: "youtube_playlist_add", Group: "youtube", Risk: Write, Scopes: manage, OnDemand: true,
			Desc:     "Add a video to one of the user's YouTube playlists (Watch later can't be changed through the API). Asks the user first.",
			Props:    map[string]any{"video": str("Video id or link"), "playlist": str("Playlist id or link (from youtube_playlists)")},
			Required: []string{"video", "playlist"},
			Ask: func(a args) (string, string) {
				return "Add this video to your YouTube playlist?", "Video: " + a.s("video") + "\nPlaylist: " + a.s("playlist")
			},
			Run: func(c *call) (string, error) {
				v, p := videoID(c.a.s("video")), playlistID(c.a.s("playlist"))
				if v == "" {
					return "", errors.New("that isn't a YouTube video id or link")
				}
				if p == "" {
					return "", errors.New("that isn't a playlist id or link")
				}
				body := map[string]any{"snippet": map[string]any{"playlistId": p, "resourceId": map[string]string{"kind": "youtube#video", "videoId": v}}}
				if err := c.json("POST", youtubeAPI+"/playlistItems?part=snippet", body, nil); err != nil {
					return "", err
				}
				return "Added " + ytWatch + v + " to https://www.youtube.com/playlist?list=" + p + ".", nil
			}},
		{Name: "youtube_subscribe", Group: "youtube", Risk: Write, Scopes: manage, OnDemand: true,
			Desc:     "Subscribe the user to a YouTube channel (a channel id, a @handle or a channel link). Asks the user first.",
			Props:    map[string]any{"channel": str("Channel id (UC…), @handle or channel link")},
			Required: []string{"channel"},
			Ask:      func(a args) (string, string) { return "Subscribe to this YouTube channel?", a.s("channel") },
			Run: func(c *call) (string, error) {
				id, err := c.channelID(c.a.s("channel"))
				if err != nil {
					return "", err
				}
				body := map[string]any{"snippet": map[string]any{"resourceId": map[string]string{"kind": "youtube#channel", "channelId": id}}}
				if err := c.json("POST", youtubeAPI+"/subscriptions?part=snippet", body, nil); err != nil {
					var ae *APIError
					if errors.As(err, &ae) && strings.Contains(ae.Body, "subscriptionDuplicate") {
						return "Already subscribed to https://www.youtube.com/channel/" + id + ".", nil
					}
					return "", err
				}
				return "Subscribed to https://www.youtube.com/channel/" + id + ".", nil
			}},
	}
}
