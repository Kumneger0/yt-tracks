#!/usr/bin/env sh

set -e

usage() {
    echo "Usage: install.sh [tag] [--root] [--no-desktop] [-h|--help]"
    echo "  tag: The version to install (e.g. v1.0.0). Defaults to latest."
    echo "  --root: Allow installation as root (not recommended)."
    echo "  --no-desktop: Skip creating a desktop/launcher icon."
    echo "  -h, --help: Show this help message."
    exit 0
}

# Parse arguments
for arg in "$@"; do
    shift
    case "$arg" in
        "--root") override_root=1 ;;
        "--no-desktop") no_desktop=1 ;;
        "-h"|"--help") usage ;;
        *)
        if echo "$arg" | grep -qv "^-"; then
            tag="$arg"
        else
            echo "Invalid option $arg" >&2
            exit 1
        fi
    esac
done

is_root() {
    [ "$(id -u)" -eq 0 ]
}

if is_root && [ "${override_root:-0}" -eq 0 ]; then
    echo "The script was run as root or with sudo. This is not recommended."
    echo "If you want to install as root, pass the '--root' parameter."
    exit 1
fi

log() {
    echo "$1"
}
OS=$(uname -s)
ARCH=$(uname -m)

bin_name="yt-tracks"
case "$OS" in
    Darwin)
        if [ "$ARCH" = "arm64" ]; then
            target="Darwin_arm64"
        else
            log "Unsupported architecture: $ARCH on Darwin. Currently only Apple Silicon (arm64) pre-built binaries are supported."
            exit 1
        fi
        ext="tar.gz"
        ;;
    Linux)
        if [ "$ARCH" = "x86_64" ]; then
            target="Linux_x86_64"
        elif [ "$ARCH" = "aarch64" ] || [ "$ARCH" = "arm64" ]; then
            target="Linux_arm64"
        else
            log "Unsupported architecture: $ARCH on Linux. Currently only x86_64 and arm64 are supported."
            exit 1
        fi
        ext="tar.gz"
        ;;
    MINGW*|MSYS*|CYGWIN*)
        if [ "$ARCH" = "x86_64" ]; then
            target="Windows_x86_64"
            bin_name="yt-tracks.exe"
        else
            log "Unsupported architecture: $ARCH on Windows. Currently only x86_64 is supported."
            exit 1
        fi
        ext="tar.gz"
        ;;
    *)
        log "Unsupported platform: $OS $ARCH"
        exit 1
        ;;
esac

command -v curl >/dev/null || { log "curl is required for installation." >&2; exit 1; }
if [ "$ext" = "tar.gz" ]; then
    command -v tar >/dev/null || { log "tar is required for installation." >&2; exit 1; }
else
    command -v unzip >/dev/null || { log "unzip is required for installation." >&2; exit 1; }
fi

repo="kumneger0/yt-tracks"
releases_uri="https://github.com/$repo/releases"

if [ -z "$tag" ]; then
    log "Fetching latest version info..."
    tag=$(curl -LsH 'Accept: application/json' "$releases_uri/latest" | sed 's/.*"tag_name":"\([^"]*\)".*/\1/')
fi

version=${tag#v}

log "Installing yt-tracks v$version for $target..."

download_uri="$releases_uri/download/v$version/yt-tracks_${target}.${ext}"

yt_tracks_dir="$HOME/.yt-tracks"
bin_dir="$yt_tracks_dir/bin"
exe="$bin_dir/$bin_name"
archive="$yt_tracks_dir/yt-tracks.$ext"
mkdir -p "$bin_dir"

curl --fail --location --progress-bar --output "$archive" "$download_uri"
if [ "$ext" = "tar.gz" ]; then
    tar -xzf "$archive" -C "$bin_dir"
else
    unzip -o "$archive" -d "$bin_dir"
fi

chmod +x "$exe"

rm "$archive"

fetch_asset() {
    if [ -f "$bin_dir/assets/$1" ]; then
        cp "$bin_dir/assets/$1" "$2"
    else
        curl -fsSL "https://raw.githubusercontent.com/$repo/main/assets/$1" -o "$2"
    fi
}

format_desktop_exec() {
    desktop_path=$(printf '%s' "$1" | sed 's/%/%%/g')
    case "$desktop_path" in
        *[[:space:]\"\'\\\>\<\~\|\&\;\$\*\?\#\(\)\`]*)
            escaped_exec=$(printf '%s' "$desktop_path" | sed 's/\\/\\\\\\\\/g; s/"/\\\\"/g; s/\$/\\\\$/g; s/`/\\\\`/g')
            printf '"%s"\n' "$escaped_exec"
            ;;
        *)
            printf '%s\n' "$desktop_path"
            ;;
    esac
}

install_desktop_icon() {
    case "$OS" in
        Linux)
            data_dir="${XDG_DATA_HOME:-$HOME/.local/share}"
            apps_dir="$data_dir/applications"
            png_dir="$data_dir/icons/hicolor/256x256/apps"
            svg_dir="$data_dir/icons/hicolor/scalable/apps"
            mkdir -p "$apps_dir" "$png_dir" "$svg_dir" "$yt_tracks_dir" || return 1
            fetch_asset "logo.png" "$png_dir/yt-tracks.png" || return 1
            fetch_asset "logo.svg" "$svg_dir/yt-tracks.svg" || return 1
            tmp_launcher=$(mktemp "$yt_tracks_dir/.launcher.XXXXXX") || return 1
            if ! fetch_asset "yt-tracks-launcher" "$tmp_launcher" || \
               ! chmod 755 "$tmp_launcher" || \
               ! mv -f "$tmp_launcher" "$yt_tracks_dir/launcher"; then
                rm -f "$tmp_launcher"
                return 1
            fi
            desktop_launcher=$(format_desktop_exec "$yt_tracks_dir/launcher") || return 1
            desktop_exec=$(format_desktop_exec "$exe") || return 1
            desktop_try_exec=$(printf '%s' "$exe" | sed 's/\\/\\\\/g') || return 1
            {
                cat << 'EOF'
[Desktop Entry]
Version=1.0
Name=yt-tracks
GenericName=Music Player
Comment=Terminal YouTube Music client
EOF
                printf 'Exec=%s %s\n' "$desktop_launcher" "$desktop_exec"
                printf 'TryExec=%s\n' "$desktop_try_exec"
                cat << 'EOF'
Icon=yt-tracks
Terminal=false
Type=Application
Categories=Audio;Music;Player;AudioVideo;
Keywords=music;youtube;ytmusic;audio;player;terminal;tui;
StartupWMClass=dev.kumneger.yt-tracks
StartupNotify=false
EOF
            } > "$apps_dir/yt-tracks.desktop" || return 1
            chmod 644 "$apps_dir/yt-tracks.desktop" "$png_dir/yt-tracks.png" "$svg_dir/yt-tracks.svg" || return 1
            command -v update-desktop-database >/dev/null 2>&1 && update-desktop-database "$apps_dir" >/dev/null 2>&1 || true
            command -v gtk-update-icon-cache >/dev/null 2>&1 && gtk-update-icon-cache -f -t "$data_dir/icons/hicolor" >/dev/null 2>&1 || true
            ;;
        Darwin)
            app_dir="$HOME/Applications/yt-tracks.app"
            macos_dir="$app_dir/Contents/MacOS"
            resources_dir="$app_dir/Contents/Resources"
            mkdir -p "$macos_dir" "$resources_dir" || return 1
            tmp_dir=$(mktemp -d) || return 1
            icon_name="yt-tracks.png"
            fetch_asset "logo.png" "$tmp_dir/logo.png" || { rm -rf "$tmp_dir"; return 1; }
            if command -v sips >/dev/null 2>&1 && command -v iconutil >/dev/null 2>&1; then
                iconset_dir="$tmp_dir/yt-tracks.iconset"
                mkdir -p "$iconset_dir" && \
                sips -z 16 16 "$tmp_dir/logo.png" --out "$iconset_dir/icon_16x16.png" >/dev/null 2>&1 && \
                sips -z 32 32 "$tmp_dir/logo.png" --out "$iconset_dir/icon_16x16@2x.png" >/dev/null 2>&1 && \
                sips -z 32 32 "$tmp_dir/logo.png" --out "$iconset_dir/icon_32x32.png" >/dev/null 2>&1 && \
                sips -z 64 64 "$tmp_dir/logo.png" --out "$iconset_dir/icon_32x32@2x.png" >/dev/null 2>&1 && \
                sips -z 128 128 "$tmp_dir/logo.png" --out "$iconset_dir/icon_128x128.png" >/dev/null 2>&1 && \
                sips -z 256 256 "$tmp_dir/logo.png" --out "$iconset_dir/icon_128x128@2x.png" >/dev/null 2>&1 && \
                sips -z 256 256 "$tmp_dir/logo.png" --out "$iconset_dir/icon_256x256.png" >/dev/null 2>&1 && \
                iconutil -c icns "$iconset_dir" -o "$resources_dir/yt-tracks.icns" >/dev/null 2>&1 && \
                icon_name="yt-tracks"
            fi
            if [ "$icon_name" = "yt-tracks.png" ]; then
                cp "$tmp_dir/logo.png" "$resources_dir/yt-tracks.png" || { rm -rf "$tmp_dir"; return 1; }
            fi
            rm -rf "$tmp_dir"
            shell_exe=$(printf '%s' "$exe" | sed "s/'/'\\\\''/g") || return 1
            {
                printf '#!/bin/sh\nset -e\nosascript - '\''%s'\'' << '\''APPLESCRIPT'\''\n' "$shell_exe"
                cat << 'EOF'
on run argv
  tell application "Terminal"
    activate
    do script (quoted form of (item 1 of argv))
  end tell
end run
APPLESCRIPT
EOF
            } > "$macos_dir/yt-tracks-launcher" || return 1
            chmod +x "$macos_dir/yt-tracks-launcher" || return 1
            cat > "$app_dir/Contents/Info.plist" << EOF || return 1
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleDevelopmentRegion</key>
	<string>en</string>
	<key>CFBundleDisplayName</key>
	<string>yt-tracks</string>
	<key>CFBundleExecutable</key>
	<string>yt-tracks-launcher</string>
	<key>CFBundleIconFile</key>
	<string>$icon_name</string>
	<key>CFBundleIdentifier</key>
	<string>dev.kumneger.yt-tracks</string>
	<key>CFBundleInfoDictionaryVersion</key>
	<string>6.0</string>
	<key>CFBundleName</key>
	<string>yt-tracks</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleShortVersionString</key>
	<string>1.0</string>
	<key>LSUIElement</key>
	<false/>
</dict>
</plist>
EOF
            lsregister="/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"
            [ -x "$lsregister" ] && "$lsregister" -f "$app_dir" >/dev/null 2>&1 || true
            ;;
        MINGW*|MSYS*|CYGWIN*)
            fetch_asset "logo.ico" "$yt_tracks_dir/yt-tracks.ico" || return 1
            if command -v powershell.exe >/dev/null 2>&1; then
                win_exe="$exe"
                win_ico="$yt_tracks_dir/yt-tracks.ico"
                if command -v cygpath >/dev/null 2>&1; then
                    win_exe=$(cygpath -w "$exe")
                    win_ico=$(cygpath -w "$yt_tracks_dir/yt-tracks.ico")
                fi
                YT_TRACKS_TARGET="$win_exe" YT_TRACKS_ICON="$win_ico" powershell.exe -NoProfile -NonInteractive -Command '
                    $shell = New-Object -ComObject WScript.Shell
                    $startMenu = Join-Path ([Environment]::GetFolderPath("Programs")) "yt-tracks.lnk"
                    $desktop = Join-Path ([Environment]::GetFolderPath("Desktop")) "yt-tracks.lnk"
                    foreach ($linkPath in @($startMenu, $desktop)) {
                        $shortcut = $shell.CreateShortcut($linkPath)
                        $shortcut.TargetPath = $env:YT_TRACKS_TARGET
                        $shortcut.WorkingDirectory = Split-Path -Parent $env:YT_TRACKS_TARGET
                        $shortcut.IconLocation = "$($env:YT_TRACKS_ICON),0"
                        $shortcut.Description = "Terminal YouTube Music client"
                        $shortcut.Save()
                    }
                ' >/dev/null 2>&1 || return 1
            fi
            ;;
    esac
}

if [ "${no_desktop:-0}" -eq 0 ]; then
    install_desktop_icon || log "Warning: could not install desktop icon."
fi
rm -rf "$bin_dir/assets"

notfound() {
    cat << EOINFO

Manually add the directory to your PATH:
export PATH="\$PATH:$bin_dir"
EOINFO
}

endswith_newline() {
    [ "$(tail -c1 "$1" | wc -l)" -gt 0 ]
}

check_shell() {
    shell_rc="$HOME/$1"
    path_export="export PATH=\"\$PATH:$bin_dir\""

    if [ "$1" = ".zshrc" ] && [ -n "${ZDOTDIR}" ]; then
        shell_rc="$ZDOTDIR/$1"
    fi

    if [ ! -f "$shell_rc" ]; then
        log "Creating $shell_rc..."
        touch "$shell_rc"
    fi

    if ! grep -q "$bin_dir" "$shell_rc"; then
        log "Adding $bin_dir to PATH in $shell_rc..."
        if [ -s "$shell_rc" ] && ! endswith_newline "$shell_rc"; then
            echo >> "$shell_rc"
        fi
        echo "$path_export" >> "$shell_rc"
    else
        log "PATH already contains $bin_dir in $shell_rc"
    fi
}

current_shell=$(basename "$SHELL")
case "$current_shell" in
    zsh) check_shell ".zshrc" ;;
    bash)
        [ -f "$HOME/.bashrc" ] && check_shell ".bashrc"
        [ -f "$HOME/.bash_profile" ] && check_shell ".bash_profile"
        ;;
    fish)
        fish_config="$HOME/.config/fish/config.fish"
        mkdir -p "$(dirname "$fish_config")"
        if ! grep -q "$bin_dir" "$fish_config" 2>/dev/null; then
            log "Adding $bin_dir to PATH in $fish_config..."
            echo "fish_add_path $bin_dir" >> "$fish_config"
        fi
        ;;
    *)
        notfound
        ;;
esac

log "Successfully installed yt-tracks to $exe"
log "Please restart your terminal or source your shell config to apply changes."
log "Run 'yt-tracks --help' to get started!"
