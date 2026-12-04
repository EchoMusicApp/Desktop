# Media tools

Echo Music needs `ffmpeg` for decoding/analysis, `yt-dlp` for resolving audio
and a JavaScript runtime for yt-dlp's challenge solver. Minimal builds do not
bundle them.

On startup the app checks the PATH. Anything missing is downloaded once into
`Echo Music Tools` beside the audio cache, that folder is prepended to PATH for
the process, and playback proceeds automatically. On macOS and Linux a system
`ffmpeg` is still required; yt-dlp and the JS runtime are downloaded
automatically.

Download failures are reported as a notice; retrying a track after the network
is back repeats the setup.

The first playback attempt waits for the setup to finish, so a fresh install no
longer fails with "Playing needs ffmpeg and yt-dlp" just because the download
is still in progress. Tool lookup also checks the private tools folder
directly, so tools downloaded by an earlier launch are found even though
Windows does not keep environment changes between processes.

On Windows every child process (`ffmpeg`, `yt-dlp`, the JS runtime, `adb` and
`taskkill`) is started with `CREATE_NO_WINDOW`. No console or terminal is
created behind the GUI app.
