# Music DNA

Music DNA shows background information about the song currently playing: the
matching Genius title and a plain-language Wikipedia summary. Open it from the
**More** menu in the side rail.

## How it works

- If a Genius API token is entered on the page, the app searches Genius for
  `"title artist"` and uses the full title of the first hit. The token is
  stored only in the local settings file and sent only to `api.genius.com`.
- The Wikipedia summary is fetched from the REST API in the selected language
  (English, Italian, Spanish, German or French). The Genius title is tried
  first, then the plain song title.
- Results are cached for the session, and network failures leave the other
  fields intact. Both lookups have a ten-second timeout.

## Limits

- A Genius token is optional; without one only Wikipedia is queried.
- Wikipedia has no article for many songs, in which case the field is empty.
- This is informational only: it does not affect playback or the queue.
