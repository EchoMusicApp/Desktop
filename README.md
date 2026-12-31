<p align="center">
  <img src="./assets/banner.png" alt="Echo Music Desktop" width="100%">
</p>

<p align="center">
  Official native desktop client for <a href="https://github.com/EchoMusicApp/Echo-Music"><strong>Echo Music</strong></a>, built in Go with hardware-accelerated rendering and zero Electron overhead.
</p>

<p align="center">
  <a href="https://desktop.echomusic.fun/">Website</a> ·
  <a href="https://github.com/EchoMusicApp/Desktop/releases/latest">Latest Release</a> ·
  <a href="https://github.com/EchoMusicApp/Echo-Music">Echo Music Android</a> ·
  <a href="https://discord.gg/Xt5hgsJJuA">Discord</a> ·
  <a href="https://support.iad1tya.cyou/">Support</a>
</p>


---

## Powered by

<a href="https://www.blacksmith.sh/"><img src="assets/blacksmith-powered.png" alt="CI powered by Blacksmith" width="240"></a>
[![Greptile: The War on Bugs](https://www.greptile.com/badge.svg)](https://www.greptile.com/?utm_source=oss_badge&utm_medium=readme&utm_campaign=greptile_for_open_source)

---

## Table of Contents

- [Powered by](#powered-by)
- [Overview](#overview)
- [Screenshots](#screenshots)
- [Features](#features)
- [Echo Connect](#echo-connect-lan-continuity--sync)
- [Installation & Setup](#installation--setup)
- [Keyboard Shortcuts](#keyboard-shortcuts)
- [Privacy & Security](#privacy--security)
- [Community](#community)
- [Support the Project](#support-the-project)
- [Credits & Upstream](#credits--upstream)
- [License & Legal](#license--legal)

---

## Overview


**Echo Music Desktop** brings the ad-free YouTube Music experience from [Echo Music](https://github.com/EchoMusicApp/Echo-Music) natively to **macOS**, **Windows**, and **Linux**. Written in Go using `mygo`, it launches quickly, uses minimal memory, and integrates deeply with desktop surfaces like the MacBook notch, menu bar / system tray, Discord Rich Presence, and a local MCP server.

---

## Screenshots


| Full-Screen 3D Album Art | Full-Screen Synced Lyrics |
| :---: | :---: |
| ![Full-Screen 3D Album Art](./assets/full%20screen%20art.png) | ![Full-Screen Synced Lyrics](./assets/full%20screen%20lyrics.png) |

---

## Features


- **Native Go + Hardware UI**: Compiled native binary with GPU-accelerated rendering and fast cold starts across macOS, Windows, and Linux.
- **MacBook Notch & Menu Bar Players**: Compact dynamic notch island with a wavy progress scrubber and live lyric line, plus a menu bar / tray mini player with Up Next queue controls.
- **Full-Screen 3D Art & Synced Lyrics**: Switch between cursor-reactive 3D tilted album art with specular highlight and big left-aligned synced lyrics with click-to-seek navigation.
- **Podcasts & Library Workspace**: Browse podcast shows, episodes, Explore, Home, Library, and Downloads from a unified left navigation rail and `⌘K` search bar.
- **10-Band Equalizer & Audio Controls**: Real-time 10-band EQ (`31 Hz – 16 kHz`) with built-in and saved custom presets, playback details from the clickable codec chip, loudness normalization, configurable track crossfade, playback speed, and audio output switching.
- **Material You & Dynamic Themes**: Monochrome, Tonal Spot, Vibrant, Expressive, and Gradient Aurora palettes with album artwork color extraction and Matugen support.
- **Offline Cache, Downloads & Listening Stats**: Automatic song caching, offline track downloads, on-device listening history & stats, Discord Rich Presence, and local MCP AI control.
- **Last.fm & ListenBrainz Scrobbling**: Send your listening to Last.fm, ListenBrainz, or both, with an offline outbox so plays are never lost when you disconnect.
- **Sleep Timer**: Stop after 5 to 120 minutes with a soft fade, or at the end of the song, from the player menu.
- **Moods, Genres & Charts**: Open YouTube Music's moods, genres and charts from Explore.
- **Year in Review**: Your top songs and artists, busiest day, longest streak and plays per month, counted on your device.
- **Skip & Hide**: Skip parts without music with [SponsorBlock](https://sponsor.ajay.app/), block artists, and hide video songs. All are off until you turn them on.
- **About This Song**: Read about a song and its artist from Wikipedia.
- **Backup & Playlist Import**: Save and restore your settings and history, and import M3U or CSV playlists, such as Spotify exports.
- **Extensions & Lossless Audio Add-ons**: Connect the same 320 kbps and lossless audio extension servers as Echo Music on Android.
- **Echo Connect (LAN Continuity & Sync)**: Pair with Echo Music Android via a 6-digit code to hand off playback at the exact millisecond, remote-control either device, auto-login your Google account, and sync local playlists, Spotify playlists, and podcast progress every 5 minutes.
- **Release Update Notifications**: Checks `EchoMusicApp/Desktop` release tags and opens [`desktop.echomusic.fun/update`](https://desktop.echomusic.fun/update) when a newer version is available.

---

## Echo Connect (LAN Continuity & Sync)


**Echo Connect** pairs **Echo Music Desktop** with **[Echo Music (Android)](https://github.com/EchoMusicApp/Echo-Music)** over your local Wi-Fi network using mDNS (`_echomusic._tcp.`) and a local HTTP/1.1 JSON API — no external servers required.

### Highlights
- **Bidirectional 6-Digit Pairing**: Pair from **Settings → Echo Connect** on either Desktop or Android using a 60-second auto-refreshing 6-digit verification code.
- **Automatic Google Account Sync**: Signs Desktop into your YouTube Music Google account automatically once paired.
- **Local & Spotify Playlist Sync**: Syncs locally created playlists bidirectionally and brings your Android Spotify playlists into **Library → Spotify Playlists** (with on-demand YouTube Music playback resolution).
- **5-Minute Background Sync & Force Sync**: Automatically syncs every 5 minutes and includes a **Force Sync** button plus timestamped **Sync Activity** logs.
- **Live Playback Handoff & Remote Control**: Switch between **This Mac** and your paired phone directly from the playerbar **Echo Connect** button or **Now Playing** device picker, with live track mirroring, seeking, transport controls, and volume sync.

📖 **Full Documentation**: See [docs/ECHO_CONNECT.md](./docs/ECHO_CONNECT.md) for setup instructions, sync behavior, API endpoints, and troubleshooting.

---

## Installation & Setup

### Downloads


Prebuilt installers and packages are published directly on [GitHub Releases](https://github.com/EchoMusicApp/Desktop/releases/latest) and on [desktop.echomusic.fun](https://desktop.echomusic.fun/):

| Platform | Architecture | Formats |
| --- | --- | --- |
| **macOS** | Apple Silicon (`arm64`) / Intel (`amd64`) | `.dmg` |
| **Windows** | `x64` (`amd64`) | `-setup-.exe`, `.zip` (Portable) |
| **Linux** | `x86_64` (`amd64`) / `arm64` | `.AppImage`, `.deb`, `.rpm`, `.tar.gz`, `.flatpak` |

### Building from Source


#### Prerequisites

- **Go** `1.27+` (see [go.mod](./go.mod))
- `curl`, `tar`, and `unzip` for fetching bundled playback tools (`yt-dlp`, `ffmpeg`, `QuickJS`)

#### Steps

1. **Clone the repository**
   ```bash
   git clone https://github.com/EchoMusicApp/Desktop.git
   cd Desktop
   ```

2. **Fetch platform media tools** *(optional for minimal builds that rely on system `PATH`)*
   ```bash
   ./scripts/fetch-tools.sh darwin-arm64
   # Supported: darwin-arm64, darwin-amd64, windows-amd64, linux-amd64, linux-arm64
   ```

3. **Run tests**
   ```bash
   go test ./...
   ```

4. **Build the desktop bundle**
   ```bash
   go tool mygo build -platform darwin/arm64
   ```
   Output artifacts are written to `build/` (configured in [mygo.json](./mygo.json)).

---

## Keyboard Shortcuts


| Action | Shortcut |
| --- | --- |
| Search songs, albums, artists, podcasts | `⌘K` / `⌘F` (or `Ctrl+K` / `Ctrl+F`) |
| Home / Explore / Library | `⌘1` / `⌘2` / `⌘3` |
| Open Settings | `⌘,` |
| Refresh view | `⌘R` |
| Close player panel / Full screen | `Esc` |
| Zoom in / out / reset | `⌘=` / `⌘-` / `⌘0` |
| Downloads / Podcasts / Listening stats | `⌘4` / `⌘5` / `⌘6` |
| Back / forward 10 seconds | `⌘[` / `⌘]` |
| Play slower / faster | `⌘⇧,` / `⌘⇧.` |
| Like the song / copy its link | `⌘L` / `⌘⇧C` |
| Player / Up next / Lyrics | `⌘P` / `⌘U` / `⌘Y` |
| Full screen player | `F11` / `⌘⇧F` |
| Go back / side menu | `Alt+←` / `⌘B` |
| Show every shortcut | `⌘/` or `F1` |


---

## Privacy & Security


- **Privacy**: See [docs/PRIVACY.md](./docs/PRIVACY.md) for details on what stays local on your device and how the optional anonymous install ping works.
- **Security**: See [SECURITY.md](./SECURITY.md) for vulnerability reporting instructions.
- **Contributing**: See [CONTRIBUTING.md](./CONTRIBUTING.md) for development setup and pull request guidelines.

---

## Community

**Discord**: [Join the Echo Music Discord server](https://discord.gg/Xt5hgsJJuA)

**Bugs & features**: open an issue in this repository, following its template. Android app issues belong in [EchoMusicApp/Echo-Music](https://github.com/EchoMusicApp/Echo-Music/issues/new/choose).

---

## Support the Project

If Echo Music Desktop has been useful to you, consider supporting its development:

- **Support page:** [support.iad1tya.cyou](https://support.iad1tya.cyou/)
- **Buy Me a Coffee:** [buymeacoffee.com/iad1tya](https://buymeacoffee.com/iad1tya)
- **GitHub Sponsors:** [github.com/sponsors/iad1tya](https://github.com/sponsors/iad1tya)

---

## Credits & Upstream


**Echo Music Desktop** is forked from and built upon **[Meiro](https://github.com/elianiva/meiro)** by **[Dicha Zelianivan Arkana (`elianiva`)](https://github.com/elianiva)**. Special thanks to `@elianiva` for creating Meiro and the native Go + `mygo` desktop foundation that made this project possible.

- **Upstream Desktop Base**: [github.com/elianiva/meiro](https://github.com/elianiva/meiro)
- **Echo Music Mobile App**: [github.com/EchoMusicApp/Echo-Music](https://github.com/EchoMusicApp/Echo-Music)


## License & Legal


- **License**: This project is licensed under the **GNU General Public License v3.0 (GPL-3.0)** — see [LICENSE](./LICENSE). In accordance with GPL-3.0, upstream copyright and license notices are preserved, and any redistributed or modified versions must also be licensed under GPL-3.0.
- **No Affiliation / Trademark Notice**: Echo Music Desktop is an independent open-source project and is **not affiliated with, endorsed by, or sponsored by YouTube, YouTube Music, Google LLC, or Alphabet Inc.** "YouTube" and "YouTube Music" are trademarks of Google LLC; all album artwork, audio streams, and metadata belong to their respective copyright holders.
- **User Responsibility**: By using this software, you agree to comply with YouTube's Terms of Service and all applicable copyright laws in your jurisdiction.
- **Third-Party Tools**: Optional bundled media utilities include `yt-dlp` (Unlicense), `FFmpeg` (LGPL/GPL), and `QuickJS` (MIT).
