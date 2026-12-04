# FLAC (Monochrome)

The **FLAC (Monochrome)** audio quality option searches the public Monochrome
catalogue for the current track and plays a lossless FLAC stream instead of
YouTube's Opus/AAC stream. Enable it under **Settings → Playback & Sound →
Audio quality** (the alternative is "Auto").

## How it works

- The track title and artist are sent to `GET /search?q=`; an ISRC is not used
  because the desktop history does not store one. Titles are normalised and
  matched by containment before the first result is accepted.
- `GET /track/<id>` with `Range: bytes=0-41` probes the FLAC STREAMINFO header
  for sample rate, channel count and bit depth. Only a valid header allows the
  stream to be used.
- The resolved URL is returned by the same audio URL resolver used for
  YouTube, so caching, seeking, queue, crossfade and automix keep working.
- If the search or probe fails, playback silently falls back to the normal
  YouTube/yt-dlp path. The effective source and codec are shown in the player
  and in **Playback details**.

## Limits

- Monochrome is a third-party public service with no SLA; its CDN rate-limits
  generic clients. The player sends a Chrome user agent, but a custom
  `extensionServer` override is not exposed in this port.
- A successful probe is required; video-only tracks and unsupported uploads
  keep using YouTube.
- The browser `Referer` header required by the CDN on some endpoints is not
  forwarded by the audio player; if a stream fails the automatic fallback
  keeps playback running.
