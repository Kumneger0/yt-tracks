# yt-tracks

listen to youtube music in your terminal

[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)
[![Docs](https://img.shields.io/badge/docs-yt--tracks.kumneger.dev-blue.svg)](https://yt-tracks.kumneger.dev)

## ✨ Preview

<div align="center">

### 🎤 Synced Lyrics
![Synced Lyrics](https://github.com/user-attachments/assets/146b3669-4396-44ca-a113-54ea674930b2)

<br />

### ➕ Playlist Management
![Create Playlist](https://github.com/user-attachments/assets/210b72ac-c755-443d-a3d7-76add0a03a06)

</div>

## 📚 Docs

check the [docs](https://yt-tracks.kumneger.dev) for the full lowdown on how to use this

## 📦 Prerequisites & Installation

Make sure `yt-dlp` and `ffmpeg` are installed and available on your `PATH`, then install a pre-built release for **Linux (x86-64 / ARM64)**, **macOS Apple Silicon**, or **Windows x86-64**:

- **Linux / macOS**:
  ```bash
  curl -fsSL https://raw.githubusercontent.com/Kumneger0/yt-tracks/main/install.sh | bash
  ```
- **Windows (PowerShell)**:
  ```powershell
  iwr -useb https://raw.githubusercontent.com/Kumneger0/yt-tracks/main/install.ps1 | iex
  ```
- **Manual / Building from source**: grab binaries from [GitHub Releases](https://github.com/Kumneger0/yt-tracks/releases) or follow [docs/install.md](docs/install.md).

Quick start:

```bash
yt-tracks setup            # optional: extract & verify the local backend runtime in advance
yt-tracks extract-cookies  # extract YouTube Music cookies from chrome, brave, chromium, edge, firefox, safari, or opera
yt-tracks                  # launch TUI
```

## 🚀 Features

- [x] Home page & personalized recommendations
- [x] Search tracks & playlists
- [x] Queue management & playback control
- [x] Synced lyrics support
- [x] Library support & like/unlike songs
- [x] Playlist management
- [ ] More browsing features

## 🖥️ Local Backend

yt-tracks compiles its YouTube Music Connect RPC backend (`yt-tracks-backend`) with
Nuitka (`--standalone`), compresses it with Zstandard (`backend.tar.zst`), and embeds
it inside the Go binary via `//go:embed`. The backend runs on `127.0.0.1` only and
requires no user-installed Python or first-run downloads — on first launch it extracts
the self-contained runtime once into your user cache directory. You can also run
`yt-tracks setup` to extract and verify it in advance.

## 🤝 Contributing

wanna help? check [contributing.md](CONTRIBUTING.md) for the details. found a bug or got ideas? [open an issue](https://github.com/Kumneger0/yt-tracks/issues)

## 📄 License

mit license see [license](LICENSE) file for details

