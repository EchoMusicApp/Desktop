# Wrapped

Wrapped turns the listening history stored on this device into nine
Spotify-style stories. Open it from the **More** item in the side rail, or
from **Settings → Storage and privacy → Wrapped**.

The stories are: intro with minute/song/artist totals, total listening time,
horizons explored, top track with a replay button, heavy rotation (top five
songs), top artist, creator circle (top five artists), listening persona and a
closing recap.

Every story is drawn inside a rounded, elevated card with large typography,
stat pills and proportional bars for the rankings and the persona axes, so the
stories read as a designed recap instead of plain text.

Stories advance automatically every 8.5 seconds; the Back, Pause and Next
buttons give manual control. The period selector switches between this year,
last year and all time, and now filters by calendar year instead of only
changing the label.

## How it works

- Playback events append the track's title, artist and duration to the local
  history store (capped at 5000 entries).
- Aggregation counts unique songs and artists, sums durations into minutes,
  ranks the top five songs and artists and computes the persona with the same
  thresholds as the Flutter app: Eclectic Explorer (>120 artists), Devoted
  Listener (>3000 minutes), Loyal Replayer (<30 songs), otherwise Curious
  Mixer.
- The radar values on the persona slide use the same normalisation as the
  mobile version.

## Limits

- Unlike the Flutter app, the desktop builds Wrapped from local history only;
  it does not fetch the signed-in YouTube Music `FEmusic_history` feed.
- Play counts before the duration field was added contribute zero minutes.
- The "Riascolta" action resolves the song through YouTube Music and needs a
  network connection.
