package extensions

import (
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The matching rules are the Android app's ExtensionManager.selectBestMatch:
// an add-on track may only stand in for the requested song when
//   - the base titles (without version qualifiers and credits) cover each
//     other, so catalogue variants such as "Portami" vs "Portami via" match;
//   - every qualifier the request carries ("remix", "live", ...) is also on
//     the candidate, so a plain original never replaces a requested remix;
//   - when both sides name an artist, they share a significant artist token.
// Duration only breaks ties.

const (
	// minTokenMatchLen is the shortest prefix accepted as the same word.
	minTokenMatchLen = 3
	// maxPrefixSuffixLen bounds how much longer the other word may be, so
	// "love"/"lover" match but "yes"/"yesterday" do not.
	maxPrefixSuffixLen = 4
)

var (
	qualifierTokens = set("remix", "rmx", "remaster", "remastered", "live", "instrumental", "acoustic",
		"extended", "radio", "edit", "demo", "deluxe", "version", "sped", "slowed", "reverb", "cover",
		"karaoke", "mix", "unplugged")
	creditTokens     = set("feat", "ft", "featuring", "prod")
	artistStopTokens = set("the", "and", "of", "with", "feat", "ft", "featuring", "prod", "vs")
	featParen        = regexp.MustCompile(`(?i)\s*\((feat\.|ft\.|featuring)\s+[^)]+\)`)
	featBracket      = regexp.MustCompile(`(?i)\s*\[(feat\.|ft\.|featuring)\s+[^]]+\]`)
	officialDash     = regexp.MustCompile(`(?i)\s*-\s*(official\s+video|official\s+audio|audio|video|lyric\s+video)`)
	officialParen    = regexp.MustCompile(`(?i)\s*\((official\s+video|official\s+audio|audio|video|lyrics?)\)`)
	officialBracket  = regexp.MustCompile(`(?i)\s*\[(official\s+video|official\s+audio|audio|video|lyrics?)\]`)
	uploadSeparator  = regexp.MustCompile(`\s+[-–—]\s+`)
	artistSeparators = ",&•;/"
)

func set(words ...string) map[string]bool {
	m := make(map[string]bool, len(words))
	for _, w := range words {
		m[w] = true
	}
	return m
}

func bestMatch(tracks []Track, title, artist string, duration time.Duration) (Track, bool) {
	want := tokenize(title)
	wantQualifiers := filter(want, func(t string) bool { return qualifierTokens[t] })
	wantBase := filter(want, func(t string) bool { return !qualifierTokens[t] && !creditTokens[t] })
	if len(wantBase) == 0 {
		return Track{}, false
	}
	artistTokens := tokenize(artist)
	var best Track
	bestScore, found := 0, false
	for _, track := range tracks {
		if strings.TrimSpace(track.ID) == "" || strings.TrimSpace(track.Title) == "" {
			continue
		}
		got := tokenize(track.Title)
		gotQualifiers := filter(got, func(t string) bool { return qualifierTokens[t] })
		gotBase := filter(got, func(t string) bool { return !qualifierTokens[t] && !creditTokens[t] })
		if len(gotBase) == 0 || !coversAllTokens(gotBase, wantBase) {
			continue
		}
		if !allQualifiersPresent(wantQualifiers, gotQualifiers) {
			continue
		}
		artistMatched := artistMatches(artistTokens, tokenize(track.Artist))
		if len(artistTokens) > 0 && !artistMatched {
			continue
		}
		var score int
		if equalTokens(gotBase, wantBase) {
			score = 100
		} else {
			matched := 0
			for _, g := range gotBase {
				for _, w := range wantBase {
					if tokensMatch(g, w) {
						matched++
						break
					}
				}
			}
			score = int(float64(matched) / float64(max(len(gotBase), len(wantBase))) * 60)
		}
		if artistMatched {
			score += 60
		}
		if sameSet(gotQualifiers, wantQualifiers) {
			score += 20
		} else if len(wantQualifiers) == 0 {
			score -= len(unique(gotQualifiers)) * 5
		}
		if duration > 0 && track.Duration > 0 {
			diff := time.Duration(track.Duration)*time.Second - duration
			if diff < 0 {
				diff = -diff
			}
			if diff <= 8*time.Second {
				score += 10
			} else if diff <= 20*time.Second {
				score += 3
			}
		}
		if !found || score > bestScore {
			best, bestScore, found = track, score, true
		}
	}
	return best, found
}

// tokenize lowercases, turns ASCII punctuation into spaces (Java's
// \p{Punct}, as on Android) and splits into words.
func tokenize(value string) []string {
	mapped := strings.Map(func(r rune) rune {
		if r < unicode.MaxASCII && unicode.IsPunct(r) || r < unicode.MaxASCII && unicode.IsSymbol(r) {
			return ' '
		}
		return unicode.ToLower(r)
	}, value)
	return strings.Fields(mapped)
}

func filter(tokens []string, keep func(string) bool) []string {
	var out []string
	for _, t := range tokens {
		if keep(t) {
			out = append(out, t)
		}
	}
	return out
}

func unique(tokens []string) map[string]bool { return set(tokens...) }

func sameSet(a, b []string) bool {
	ua, ub := unique(a), unique(b)
	if len(ua) != len(ub) {
		return false
	}
	for t := range ua {
		if !ub[t] {
			return false
		}
	}
	return true
}

func equalTokens(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func allQualifiersPresent(want, got []string) bool {
	for _, w := range want {
		ok := false
		for _, g := range got {
			ok = ok || tokensMatch(g, w)
		}
		if !ok {
			return false
		}
	}
	return true
}

// artistMatches needs one shared significant token; generic words such as
// "the" do not count, so "The Fray" never matches "The Band".
func artistMatches(want, got []string) bool {
	significant := func(tokens []string) []string {
		return filter(tokens, func(t string) bool { return utf8.RuneCountInString(t) >= 2 && !artistStopTokens[t] })
	}
	w, g := significant(want), unique(significant(got))
	for _, t := range w {
		if g[t] {
			return true
		}
	}
	return false
}

// coversAllTokens is true when every token of the shorter list has a match
// in the longer one.
func coversAllTokens(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	fewer, more := a, b
	if len(b) < len(a) {
		fewer, more = b, a
	}
	for _, f := range fewer {
		ok := false
		for _, m := range more {
			ok = ok || tokensMatch(f, m)
		}
		if !ok {
			return false
		}
	}
	return true
}

func tokensMatch(a, b string) bool {
	if a == b {
		return true
	}
	shorter, longer := a, b
	if utf8.RuneCountInString(b) < utf8.RuneCountInString(a) {
		shorter, longer = b, a
	}
	short, long := utf8.RuneCountInString(shorter), utf8.RuneCountInString(longer)
	if short < minTokenMatchLen {
		return false
	}
	return strings.HasPrefix(longer, shorter) && long-short <= maxPrefixSuffixLen
}

func cleanTitle(title string) string {
	for _, re := range []*regexp.Regexp{featParen, featBracket, officialDash, officialParen, officialBracket} {
		title = re.ReplaceAllString(title, "")
	}
	return strings.TrimSpace(title)
}

// uploadIdentity reads "Artist - Title" uploads, such as fan uploads on
// someone else's channel, where the channel is not the artist.
func uploadIdentity(title string) (song, artist string, ok bool) {
	parts := uploadSeparator.Split(cleanTitle(title), 2)
	if len(parts) != 2 {
		return "", "", false
	}
	left, right := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	if left == "" || right == "" {
		return "", "", false
	}
	return right, left, true
}

func primaryArtist(artist string) string {
	for _, part := range strings.FieldsFunc(artist, func(r rune) bool { return strings.ContainsRune(artistSeparators, r) }) {
		if p := strings.TrimSpace(part); p != "" {
			return p
		}
	}
	return strings.TrimSpace(artist)
}
