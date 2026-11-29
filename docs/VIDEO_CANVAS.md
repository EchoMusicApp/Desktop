# Video canvas (beta)

An opt-in backdrop behind the full-screen player. It mirrors the Android app's
canvas: a muted five-second clip is taken from the centre of the song's video
and looped behind the artwork and lyrics. Audio playback is never changed.

Enable it under **Settings → Playback & Sound → Stems (beta) → Video canvas**.

## How it works

- The official music video is searched for by cleaned title and artist instead
  of using the track's own video ID, which is often an auto-generated "Topic"
  upload with a still cover. Titles containing "official audio", "lyrics",
  "visualizer", "karaoke" and similar words are rejected, and every significant
  word of the title must appear in the candidate video's title.
- The video stream is resolved anonymously through the same YouTube client used
  for artwork and playback metadata. Progressive MP4 formats are preferred.
- The bundled `ffmpeg` extracts a 480 px, 10 fps, five-second animated GIF into
  `Echo Music Canvas Cache` beside the audio cache. Completed clips stay valid
  for seven days; interrupted extracts are removed after twelve hours.
- mygo decodes the GIF as a looping video, so no new native media backend is
  added to the app. The backdrop only renders while the song is playing.
- The canvas and separated stems are mutually exclusive: entering stem mode
  closes the video player so its frame decoder cannot compete with the four
  synchronized stem players. Turning stems off loads the canvas again.

## Limits

- Videos that YouTube marks unplayable, or tracks with no matching music video,
  have no canvas; the normal artwork stays on screen.
- A missing clip only affects the backdrop. Playback, stems, automix and the
  queue continue normally.
- The first song with the option enabled needs a short download and extract.
