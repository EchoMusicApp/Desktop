package youtube

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

// Comment is one YouTube comment shown under a song.
type Comment struct {
	ID         string `json:"id"`
	Author     string `json:"author"`
	Text       string `json:"text"`
	AvatarURL  string `json:"avatarUrl,omitempty"`
	Published  string `json:"published,omitempty"`
	Votes      string `json:"votes,omitempty"`
	ReplyCount int    `json:"replyCount,omitempty"`
}

// CommentPage is one page of comments plus the token for the next one.
type CommentPage struct {
	Comments     []Comment `json:"comments"`
	Continuation string    `json:"continuation,omitempty"`
}

// GetComments fetches the first comment page for a video through the
// anonymous InnerTube "next" endpoint. It does not use the Data API and needs
// no credentials.
func (c *Client) GetComments(ctx context.Context, videoID string) (*CommentPage, error) {
	if strings.TrimSpace(videoID) == "" {
		return nil, errors.New("youtube: comments require a video ID")
	}
	raw, err := c.executeAs(ctx, webClient, false, "next", map[string]any{
		"videoId": videoID,
	})
	if err != nil {
		return nil, err
	}
	root := decodeResponse(raw)
	if root == nil {
		return nil, errors.New("youtube: empty comments response")
	}
	token := findCommentContinuation(root)
	if token == "" {
		return &CommentPage{Comments: []Comment{}}, nil
	}
	return c.ContinueComments(ctx, token)
}

// ContinueComments fetches a comment page using a continuation token.
func (c *Client) ContinueComments(ctx context.Context, token string) (*CommentPage, error) {
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("youtube: comment continuation token is required")
	}
	raw, err := c.executeAs(ctx, webClient, false, "next", map[string]any{
		"continuation": token,
	})
	if err != nil {
		return nil, err
	}
	root := decodeResponse(raw)
	if root == nil {
		return nil, errors.New("youtube: empty comments response")
	}
	return parseCommentPage(root), nil
}

func findCommentContinuation(root any) string {
	var token string
	walkJSON(root, func(object *jsonObject) {
		if token != "" {
			return
		}
		renderer, _ := object.get("continuationItemRenderer").(*jsonObject)
		if renderer == nil {
			return
		}
		endpoint, _ := renderer.get("continuationEndpoint").(*jsonObject)
		command, _ := endpoint.get("continuationCommand").(*jsonObject)
		if value, ok := command.get("token").(string); ok && value != "" {
			token = value
		}
	})
	return token
}

func parseCommentPage(root any) *CommentPage {
	page := &CommentPage{Comments: []Comment{}}
	seen := make(map[string]bool)
	walkJSON(root, func(object *jsonObject) {
		if renderer, ok := object.get("commentRenderer").(*jsonObject); ok {
			if comment, ok := parseCommentRenderer(renderer); ok && !seen[comment.ID] {
				seen[comment.ID] = true
				page.Comments = append(page.Comments, comment)
			}
		}
		if thread, ok := object.get("commentThreadRenderer").(*jsonObject); ok {
			if comment, ok := parseCommentThread(thread); ok && !seen[comment.ID] {
				seen[comment.ID] = true
				page.Comments = append(page.Comments, comment)
			}
		}
		if payload, ok := object.get("commentEntityPayload").(*jsonObject); ok {
			if comment, ok := parseCommentEntity(payload); ok && !seen[comment.ID] {
				seen[comment.ID] = true
				page.Comments = append(page.Comments, comment)
			}
		}
		if renderer, ok := object.get("continuationItemRenderer").(*jsonObject); ok {
			endpoint, _ := renderer.get("continuationEndpoint").(*jsonObject)
			command, _ := endpoint.get("continuationCommand").(*jsonObject)
			if value, ok := command.get("token").(string); ok && value != "" && page.Continuation == "" {
				page.Continuation = value
			}
		}
	})
	return page
}

func parseCommentThread(thread *jsonObject) (Comment, bool) {
	comment, ok := thread.get("comment").(*jsonObject)
	if !ok {
		return Comment{}, false
	}
	renderer, ok := comment.get("commentRenderer").(*jsonObject)
	if !ok {
		return Comment{}, false
	}
	return parseCommentRenderer(renderer)
}

func parseCommentRenderer(renderer *jsonObject) (Comment, bool) {
	id, _ := renderer.get("commentId").(string)
	text := rendererText(renderer.get("contentText"))
	if id == "" || strings.TrimSpace(text) == "" {
		return Comment{}, false
	}
	author := rendererText(renderer.get("authorText"))
	votes := rendererText(renderer.get("voteCount"))
	published := rendererText(renderer.get("publishedTimeText"))
	avatar := lastThumbnail(renderer.get("authorThumbnail"))
	return Comment{
		ID: id, Author: author, Text: text, Published: published,
		Votes: votes, AvatarURL: avatar, ReplyCount: jsonInt(renderer.get("replyCount")),
	}, true
}

func parseCommentEntity(payload *jsonObject) (Comment, bool) {
	properties, _ := payload.get("properties").(*jsonObject)
	if properties == nil {
		return Comment{}, false
	}
	id, _ := properties.get("commentId").(string)
	content, _ := properties.get("content").(*jsonObject)
	text, _ := content.get("content").(string)
	if id == "" || strings.TrimSpace(text) == "" {
		return Comment{}, false
	}
	authorObject, _ := properties.get("author").(*jsonObject)
	author, _ := authorObject.get("displayName").(string)
	toolbar, _ := payload.get("toolbar").(*jsonObject)
	votes := ""
	if toolbar != nil {
		if value, ok := toolbar.get("likeCountNotliked").(string); ok {
			votes = value
		} else {
			votes = strconv.Itoa(jsonInt(toolbar.get("likeCountNotliked")))
		}
	}
	published, _ := properties.get("publishedTime").(string)
	return Comment{ID: id, Author: author, Text: text, Votes: votes, Published: published}, true
}

func lastThumbnail(value any) string {
	object, ok := value.(*jsonObject)
	if !ok {
		return ""
	}
	thumbnails, ok := object.get("thumbnails").([]any)
	if !ok || len(thumbnails) == 0 {
		return ""
	}
	last, ok := thumbnails[len(thumbnails)-1].(*jsonObject)
	if !ok {
		return ""
	}
	url, _ := last.get("url").(string)
	return url
}

func jsonInt(value any) int {
	switch v := value.(type) {
	case float64:
		return int(v)
	case string:
		n, _ := strconv.Atoi(v)
		return n
	}
	return 0
}

// walkJSON visits every object in an InnerTube response, including objects
// nested in arrays, so renderer discovery does not depend on a fixed path.
func walkJSON(value any, visit func(*jsonObject)) {
	switch node := value.(type) {
	case *jsonObject:
		visit(node)
		for _, member := range node.members {
			walkJSON(member.value, visit)
		}
	case []any:
		for _, child := range node {
			walkJSON(child, visit)
		}
	}
}
