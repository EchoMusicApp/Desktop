// Package wikipedia finds the articles about a song and its artist.
package wikipedia

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const maxReply = 2 << 20

type Article struct {
	Title   string
	Summary string
	Text    string
	URL     string
}

type About struct {
	Song, Artist Article
}

type Client struct {
	BaseURL string
	HTTP    *http.Client
}

var (
	extras     = regexp.MustCompile(`(?i)\s*[(\[][^)\]]*\b(official|video|audio|lyrics?|feat|ft|remaster(ed)?|visuali[sz]er|live|version|edit|from)\b[^)\]]*[)\]]`)
	suffix     = regexp.MustCompile(`(?i)\s+-\s+[^-]*\b(remaster(ed)?|live|version|edit|mix)\b.*$`)
	musicWords = regexp.MustCompile(`(?i)\b(singer|songwriter|musician|band|rapper|composer|duo|group|dj|producer|pianist|guitarist|violinist|orchestra|vocalist|artist|quartet|trio|choir|ensemble|supergroup)\b`)
	songWords  = regexp.MustCompile(`(?i)\b(song|single|track|soundtrack|instrumental|composition|recorded by|written by)\b`)
	listTitle  = regexp.MustCompile(`(?i)^(list of|lists of)\b|discography$|filmography$`)
)

// Lookup returns empty articles when nothing on Wikipedia clearly matches.
func (c Client) Lookup(ctx context.Context, title, artist string) (About, error) {
	title = strings.TrimSpace(suffix.ReplaceAllString(extras.ReplaceAllString(title, ""), ""))
	lead, _, _ := strings.Cut(artist, ", ")
	lead, _, _ = strings.Cut(lead, " & ")
	pages, err := c.search(ctx, title+" "+lead+" song")
	if err != nil {
		return About{}, err
	}
	var about About
	for _, p := range pages {
		if about.Song.Title == "" && isSong(p, title, lead) {
			about.Song = p
		}
		if about.Artist.Title == "" && isArtist(p, lead) {
			about.Artist = p
		}
	}
	if about.Artist.Title == "" && lead != "" {
		if pages, err = c.search(ctx, lead+" musician"); err != nil {
			return about, nil
		}
		if i := slices.IndexFunc(pages, func(p Article) bool { return isArtist(p, lead) }); i >= 0 {
			about.Artist = pages[i]
		}
	}
	return about, nil
}

func isSong(p Article, title, artist string) bool {
	words := p.Summary + " " + p.Text
	return title != "" && !listTitle.MatchString(p.Title) && plain(baseTitle(p.Title)) == plain(title) &&
		songWords.MatchString(words) && (artist == "" || strings.Contains(plain(p.Title+" "+words), plain(artist)))
}

func isArtist(p Article, artist string) bool {
	return artist != "" && plain(baseTitle(p.Title)) == plain(artist) && musicWords.MatchString(p.Summary+" "+firstSentence(p.Text))
}

func baseTitle(title string) string {
	base, _, _ := strings.Cut(title, " (")
	return base
}

func firstSentence(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return line
}

// plain keeps letters, marks and digits of every script, so "HUNTR/X" matches "Huntr x".
func plain(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, text)
}

func (c Client) search(ctx context.Context, query string) ([]Article, error) {
	base := c.BaseURL
	if base == "" {
		base = "https://en.wikipedia.org"
	}
	q := url.Values{
		"action": {"query"}, "generator": {"search"}, "gsrsearch": {query}, "gsrlimit": {"5"},
		"prop": {"extracts|description|info"}, "exintro": {"1"}, "explaintext": {"1"}, "exlimit": {"max"}, "inprop": {"url"},
		"format": {"json"}, "formatversion": {"2"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/w/api.php?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "EchoMusicDesktop")
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("wikipedia: status %d", resp.StatusCode)
	}
	type page struct {
		Index       int    `json:"index"`
		Title       string `json:"title"`
		Description string `json:"description"`
		Extract     string `json:"extract"`
		URL         string `json:"fullurl"`
	}
	var reply struct {
		Query struct {
			Pages []page `json:"pages"`
		} `json:"query"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReply)).Decode(&reply); err != nil {
		return nil, fmt.Errorf("wikipedia: %w", err)
	}
	pages := reply.Query.Pages
	slices.SortFunc(pages, func(a, b page) int { return a.Index - b.Index })
	articles := make([]Article, 0, len(pages))
	for _, p := range pages {
		if strings.TrimSpace(p.Extract) != "" {
			articles = append(articles, Article{Title: p.Title, Summary: p.Description, Text: strings.TrimSpace(p.Extract), URL: p.URL})
		}
	}
	return articles, nil
}
