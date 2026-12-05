package extensions

import (
	"testing"
	"time"
)

func TestTokenMatchingKeepsDifferentWordsApart(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"love", "lover", true},
		{"run", "running", true},
		{"yes", "yesterday", false},
		{"go", "gone", false},
		{"hello", "hello", true},
	}
	for _, c := range cases {
		if got := tokensMatch(c.a, c.b); got != c.want {
			t.Errorf("tokensMatch(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestBestMatchNeedsTheSameArtist(t *testing.T) {
	tracks := []Track{
		{ID: "wrong", Title: "Halo", Artist: "Some Cover Band"},
		{ID: "right", Title: "Halo", Artist: "Beyoncé"},
	}
	got, ok := bestMatch(tracks, "Halo", "Beyoncé", 0)
	if !ok || got.ID != "right" {
		t.Fatalf("bestMatch = %+v, %v; want the Beyoncé track", got, ok)
	}
	if _, ok := bestMatch(tracks[:1], "Halo", "Beyoncé", 0); ok {
		t.Error("a same-titled song by another artist was accepted")
	}
}

func TestBestMatchNeverSwapsARemixForTheOriginal(t *testing.T) {
	original := []Track{{ID: "o", Title: "Levitating", Artist: "Dua Lipa"}}
	if _, ok := bestMatch(original, "Levitating (Remix)", "Dua Lipa", 0); ok {
		t.Error("the plain original stood in for a requested remix")
	}
	both := []Track{
		{ID: "remix", Title: "Levitating (Remix)", Artist: "Dua Lipa"},
		{ID: "o", Title: "Levitating", Artist: "Dua Lipa"},
	}
	if got, _ := bestMatch(both, "Levitating", "Dua Lipa", 0); got.ID != "o" {
		t.Errorf("asking for the original picked %q", got.ID)
	}
}

func TestBestMatchDoesNotConfuseYesWithYesterday(t *testing.T) {
	tracks := []Track{{ID: "y", Title: "Yesterday", Artist: "The Beatles"}}
	if _, ok := bestMatch(tracks, "Yes", "The Beatles", 0); ok {
		t.Error(`"Yes" matched "Yesterday"`)
	}
}

func TestTheArtistGateIgnoresGenericWords(t *testing.T) {
	tracks := []Track{{ID: "x", Title: "Home", Artist: "The Band"}}
	if _, ok := bestMatch(tracks, "Home", "The Fray", 0); ok {
		t.Error(`"The Fray" matched "The Band" on "the"`)
	}
}

func TestDurationBreaksTies(t *testing.T) {
	tracks := []Track{
		{ID: "long", Title: "Song", Artist: "Artist", Duration: 400},
		{ID: "close", Title: "Song", Artist: "Artist", Duration: 201},
	}
	if got, _ := bestMatch(tracks, "Song", "Artist", 200*time.Second); got.ID != "close" {
		t.Errorf("picked %q, want the track whose length matches", got.ID)
	}
}

func TestCleanTitleAndUploadIdentity(t *testing.T) {
	if got := cleanTitle("Song (feat. Someone) [Official Video]"); got != "Song" {
		t.Errorf("cleanTitle = %q", got)
	}
	song, artist, ok := uploadIdentity("Arijit Singh - Tum Hi Ho (Official Audio)")
	if !ok || song != "Tum Hi Ho" || artist != "Arijit Singh" {
		t.Errorf("uploadIdentity = %q, %q, %v", song, artist, ok)
	}
	if _, _, ok := uploadIdentity("Just A Title"); ok {
		t.Error("a title without a separator was split")
	}
}

func TestNonLatinTitlesMatch(t *testing.T) {
	tracks := []Track{{ID: "bn", Title: "আমার সোনার বাংলা", Artist: "রবীন্দ্রনাথ ঠাকুর"}}
	if _, ok := bestMatch(tracks, "আমার সোনার বাংলা", "রবীন্দ্রনাথ ঠাকুর", 0); !ok {
		t.Error("a Bengali title did not match itself")
	}
}

func TestPrimaryArtist(t *testing.T) {
	for in, want := range map[string]string{"A, B": "A", "A & B": "A", ", ": ",", "Solo": "Solo"} {
		if got := primaryArtist(in); got != want {
			t.Errorf("primaryArtist(%q) = %q, want %q", in, got, want)
		}
	}
}
