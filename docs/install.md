# Building from Source

## Prerequisites

Before building `yt-tracks` from source, ensure you have the following installed:

- **[Go](https://go.dev/dl/)** (v1.26 or higher)
- **[uv](https://docs.astral.sh/uv/)** (Python package manager, for building the backend)
- **[buf](https://buf.build/)** (protobuf code generation, for building the backend)
- **C compiler** (`gcc`/`clang`/`MSVC`) and **`patchelf`** (Linux, required by Nuitka to compile the standalone Python backend)

- **System Dependencies**:
  - **[yt-dlp](https://github.com/yt-dlp/yt-dlp)**: Required for extracting and fetching YouTube Music audio stream URLs
  - **[ffmpeg](https://ffmpeg.org/)**: Required for audio stream decoding and playback

## Backend

yt-tracks compiles its YouTube Music Connect RPC backend (`yt-tracks-backend`) with
Nuitka (`--standalone`), compresses it with Zstandard (`backend.tar.zst`), and embeds
it inside the Go binary via `//go:embed`. The backend runs on `127.0.0.1` only and
requires no user-installed Python or first-run network downloads — on first launch it
extracts the self-contained runtime once into your cache directory.

## Installation Steps

### 1. Clone the Repository

```bash
git clone https://github.com/kumneger0/yt-tracks.git
cd yt-tracks
```

### 2. Build the Python Backend

Compile the Python backend with Nuitka (`--standalone`) and archive it as `backend.tar.zst` for embedding:

```bash
make backend
```

This generates the Python protobuf stubs, compiles `grpc_server` into a standalone native
bundle with Nuitka, and archives it to `internal/backend/binaries/<goos>_<goarch>/backend.tar.zst`
for Go's static `//go:embed` files.

### 3. Build the Go Application

Build the application binary:

```bash
make build
```

> **Note:** Run `make backend` before `make build`. Without the embedded backend,
> there is no Connect RPC server to connect to.

> **Note for Linux Users:**
> Ensure `gcc` is installed on your system to support CGO audio bindings:
> ```bash
> CGO_ENABLED=1 make build
> ```

### 4. Install & Launch

To install `yt-tracks` to `/usr/local/bin`:

```bash
make install
```

Or run the built binary directly:

```bash
./yt-tracks
```

Optionally, extract and verify the local backend runtime before launching the TUI:

```bash
./yt-tracks setup
```

### 5. Authenticate with YouTube Music

To access your playlists, liked songs, and library, extract session cookies from your browser:

```bash
yt-tracks extract-cookies
```

---

## Support & Troubleshooting

If you encounter issues during installation or build:
- Ensure `yt-dlp` and `ffmpeg` are in your system `PATH`.
- Check application logs via `yt-tracks log`.
- For local backend startup failures, run `yt-tracks setup` to verify extraction and inspect backend startup logs.
- Open an issue on [GitHub Issues](https://github.com/Kumneger0/yt-tracks/issues).
