package youtube

import (
	"encoding/json"
	"testing"
)

func TestParseCommentPage(t *testing.T) {
	raw := json.RawMessage(`{"onResponseReceivedEndpoints":[{"appendContinuationItemsAction":{"continuationItems":[
		{"commentRenderer":{"commentId":"c1","contentText":{"runs":[{"text":"Hello "},{"text":"world"}]},"authorText":{"runs":[{"text":"Alice"}]},"authorThumbnail":{"thumbnails":[{"url":"small"},{"url":"large"}]},"publishedTimeText":{"runs":[{"text":"2 days ago"}]},"voteCount":{"runs":[{"text":"12"}]},"replyCount":3}},
		{"commentThreadRenderer":{"comment":{"commentRenderer":{"commentId":"c2","contentText":{"simpleText":"Nested reply"},"authorText":{"simpleText":"Bob"},"replyCount":0}}}},
		{"continuationItemRenderer":{"continuationEndpoint":{"continuationCommand":{"token":"next-page"}}}}
	]}}]}`)
	page := parseCommentPage(decodeResponse(raw))
	if len(page.Comments) != 2 {
		t.Fatalf("comments = %+v", page.Comments)
	}
	first := page.Comments[0]
	if first.ID != "c1" || first.Text != "Hello world" || first.Author != "Alice" ||
		first.AvatarURL != "large" || first.Published != "2 days ago" || first.Votes != "12" || first.ReplyCount != 3 {
		t.Fatalf("first comment = %+v", first)
	}
	if page.Comments[1].ID != "c2" || page.Comments[1].Text != "Nested reply" {
		t.Fatalf("second comment = %+v", page.Comments[1])
	}
	if page.Continuation != "next-page" {
		t.Fatalf("continuation = %q", page.Continuation)
	}
}

func TestParseCommentEntityPayload(t *testing.T) {
	raw := json.RawMessage(`{"frameworkUpdates":{"entityBatchUpdate":{"mutations":[
		{"payload":{"commentEntityPayload":{"properties":{"commentId":"e1","content":{"content":"Modern comment"},"author":{"displayName":"Carol"},"publishedTime":"1 week ago"},"toolbar":{"likeCountNotliked":"42"}}}}
	]}}}`)
	page := parseCommentPage(decodeResponse(raw))
	if len(page.Comments) != 1 {
		t.Fatalf("comments = %+v", page.Comments)
	}
	got := page.Comments[0]
	if got.ID != "e1" || got.Text != "Modern comment" || got.Author != "Carol" || got.Votes != "42" {
		t.Fatalf("comment = %+v", got)
	}
}

func TestFindCommentContinuation(t *testing.T) {
	raw := json.RawMessage(`{
  "engagementPanels": [
    {
      "engagementPanelSectionListRenderer": {
        "panelIdentifier": "engagement-panel-comments-section",
        "content": {
          "sectionListRenderer": {
            "contents": [
              {
                "itemSectionRenderer": {
                  "contents": [
                    {
                      "continuationItemRenderer": {
                        "continuationEndpoint": {
                          "continuationCommand": {
                            "token": "first-page"
                          }
                        }
                      }
                    }
                  ]
                }
              }
            ]
          }
        }
      }
    }
  ]
}`)
	if got := findCommentContinuation(decodeResponse(raw)); got != "first-page" {
		t.Fatalf("continuation = %q", got)
	}
	if got := findCommentContinuation(decodeResponse(json.RawMessage(`{}`))); got != "" {
		t.Fatalf("unexpected continuation %q", got)
	}
}
