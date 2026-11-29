# YouTube comments

Comments are available from the **Comments** button in the full-screen player.
The sheet fetches them through the anonymous InnerTube `next` endpoint, so no
Google account or API key is needed.

## How it works

- The first request uses the video ID of the current song and discovers the
  comments continuation token. A second request returns the first comment page.
- Both classic `commentRenderer` / `commentThreadRenderer` payloads and modern
  `commentEntityPayload` mutations are parsed and deduplicated by comment ID.
- Author, published time, text, like count and reply count are shown. A
  **Load more** button follows the continuation token returned with each page.
- Replies are counted but not expanded; the original Flutter implementation
  had the same limitation.

## Limits

- The `next` response shape is undocumented and may change without notice.
- Videos with comments disabled show an empty sheet.
- Network failures are shown in the sheet; playback is never affected.
