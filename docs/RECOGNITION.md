# Echo Find (offline song recognition)

Echo Find identifies music playing around you using only the songs already on
this device. There is no account, no external recognition service and no audio
upload.

Open it from the **More** item in the side rail, or from
**Settings → Storage and privacy → Echo Find**.

## How it works

1. **Index the library** — the app scans the local Music folder (or the home
   folder when it does not exist), decodes the first 25 seconds of every
   supported audio file to 16 kHz mono PCM with the bundled `ffmpeg` and stores
   a set of spectral landmarks in `Echo Music Recognition Cache`.
2. **Recognize** — eight seconds are captured from the default microphone
   (Windows DirectShow, macOS AVFoundation, Linux ALSA). The same landmark
   extraction is applied to the recording and each indexed song is scored with
   a Jaccard intersection over the two hash sets. The best score wins.
3. **Play** — the match can be resolved through YouTube Music and played in
   Echo. This is the only step that needs a network connection.

Landmarks are the six strongest FFT bins of each 1024-sample frame (512-sample
hop), paired inside 0.64-second time buckets. The implementation is a direct
port of the Flutter app's fingerprint, with one bug fixed: the original never
inserted a bin into its empty "top" list and therefore never produced any
landmarks.

## Limits

- Only songs in the indexed library can be identified. This is not a Shazam
  replacement and there is no confidence threshold beyond a non-zero overlap.
- Microphone access is governed by the operating system; no permission dialog
  is shown by the app itself.
- Indexing a large library takes time and disk space; progress is shown while
  it runs and the buttons are disabled until it finishes.
- Indexing and recognition wait for the media tools to be ready, so a fresh
  install does not fail with a missing-ffmpeg error.
- The match score is informational; similar songs can share landmarks.
