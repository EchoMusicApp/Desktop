package youtube

import "testing"

func TestMoodGroups(t *testing.T) {
	got, err := moodGroups([]byte(`{"contents":{"singleColumnBrowseResultsRenderer":{"tabs":[{"tabRenderer":{"content":{"sectionListRenderer":{"contents":[
		{"gridRenderer":{"header":{"gridHeaderRenderer":{"title":{"runs":[{"text":"Moods & moments"}]}}},"items":[
			{"musicNavigationButtonRenderer":{"buttonText":{"runs":[{"text":"Chill"}]},"solid":{"leftStripeColor":4288988671},"clickCommand":{"browseEndpoint":{"browseId":"x","params":"chill-params"}}}},
			{"musicNavigationButtonRenderer":{"buttonText":{"runs":[{"text":"No page"}]}}}]}},
		{"gridRenderer":{"items":[]}}]}}}}]}}}`))
	if err != nil || len(got) != 1 || len(got[0].Moods) != 1 {
		t.Fatalf("moodGroups = %+v, %v; want one group with one mood", got, err)
	}
	if want := (Mood{Title: "Chill", Params: "chill-params", Color: 4288988671}); got[0].Title != "Moods & moments" || got[0].Moods[0] != want {
		t.Errorf("moodGroups = %+v", got)
	}
}
