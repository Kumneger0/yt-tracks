#!/bin/bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

detect_selected_platform() {
    if command -v go >/dev/null 2>&1; then
        echo "$(go env GOOS)_$(go env GOARCH)"
        return
    fi
    local os_name arch_name
    os_name="$(uname -s | tr '[:upper:]' '[:lower:]')"
    arch_name="$(uname -m)"
    case "$arch_name" in
        x86_64|amd64) arch_name="amd64" ;;
        arm64|aarch64) arch_name="arm64" ;;
    esac
    echo "${os_name}_${arch_name}"
}

if [ "${SKIP_BACKEND_BUILD:-0}" = "1" ]; then
    selected_platform=""
    args=("$@")
    i=0
    while [ "$i" -lt "${#args[@]}" ]; do
        arg="${args[$i]}"
        case "$arg" in
            --platform=*)
                selected_platform="${arg#--platform=}"
                ;;
            --platform)
                i=$((i + 1))
                if [ "$i" -lt "${#args[@]}" ]; then
                    selected_platform="${args[$i]}"
                fi
                ;;
        esac
        i=$((i + 1))
    done

    platforms=()
    if [ -n "$selected_platform" ]; then
        platforms=("$selected_platform")
    elif [ -n "${BACKEND_PLATFORMS:-}" ]; then
        read -r -a platforms <<< "$BACKEND_PLATFORMS"
    else
        platforms=("$(detect_selected_platform)")
    fi

    for p in "${platforms[@]}"; do
        archive="internal/backend/binaries/${p}/backend.tar.zst"
        if [ ! -s "$archive" ]; then
            echo "Error: SKIP_BACKEND_BUILD=1 set, but required backend archive is missing or empty: $archive" >&2
            exit 1
        fi
    done

    echo "--> SKIP_BACKEND_BUILD=1 set; verified staged backend archive(s): ${platforms[*]}"
    exit 0
fi

exec uv run python scripts/build_backend.py "$@"
