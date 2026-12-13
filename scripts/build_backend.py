"""Build the Python Connect RPC backend with Nuitka (--standalone) and archive it as .tar.zst."""

from __future__ import annotations

import argparse
import os
import platform
import shutil
import subprocess
import sys
import tarfile
from dataclasses import dataclass
from enum import StrEnum
from pathlib import Path

import zstandard as zstd

CORE_ROOT = Path(__file__).resolve().parent.parent


class TargetPlatform(StrEnum):
    LINUX_AMD64 = "linux_amd64"
    LINUX_ARM64 = "linux_arm64"
    DARWIN_ARM64 = "darwin_arm64"
    WINDOWS_AMD64 = "windows_amd64"

    @property
    def exe_name(self) -> str:
        if self is TargetPlatform.WINDOWS_AMD64:
            return "yt-tracks-backend.exe"
        return "yt-tracks-backend"


@dataclass(frozen=True)
class BuildArgs:
    platform: TargetPlatform
    zstd_level: int


def detect_platform() -> TargetPlatform:
    sys_name = platform.system().lower()
    machine = platform.machine().lower()

    goos_map = {
        "linux": "linux",
        "darwin": "darwin",
        "windows": "windows",
    }
    goarch_map = {
        "x86_64": "amd64",
        "amd64": "amd64",
        "arm64": "arm64",
        "aarch64": "arm64",
    }

    goos = goos_map.get(sys_name)
    goarch = goarch_map.get(machine)
    if not goos or not goarch:
        raise SystemExit(f"Unsupported host platform for Nuitka backend build: {sys_name}/{machine}")

    try:
        return TargetPlatform(f"{goos}_{goarch}")
    except ValueError as exc:
        raise SystemExit(f"Unsupported target platform: {goos}_{goarch}") from exc


def archive_dir(src_dir: Path, output_path: Path, level: int = 19) -> None:
    if not src_dir.is_dir():
        raise SystemExit(f"Source directory does not exist: {src_dir}")

    output_path.parent.mkdir(parents=True, exist_ok=True)
    tmp_path = output_path.with_suffix(output_path.suffix + ".tmp")

    cctx = zstd.ZstdCompressor(level=level, threads=-1)
    with tmp_path.open("wb") as raw_out, cctx.stream_writer(raw_out) as zstd_out:
        with tarfile.open(fileobj=zstd_out, mode="w|") as tar:
            for root, dirs, files in os.walk(src_dir, followlinks=False):
                dirs.sort()
                files.sort()
                root_path = Path(root)
                rel_root = root_path.relative_to(src_dir)
                if rel_root != Path("."):
                    tar.add(root_path, arcname=rel_root.as_posix(), recursive=False)
                for dir_name in dirs:
                    dir_path = root_path / dir_name
                    if dir_path.is_symlink():
                        tar.add(dir_path, arcname=(rel_root / dir_name).as_posix(), recursive=False)
                for file_name in files:
                    file_path = root_path / file_name
                    tar.add(file_path, arcname=(rel_root / file_name).as_posix(), recursive=False)

    _ = tmp_path.replace(output_path)


def run(cmd: list[str], cwd: Path) -> None:
    print(f"   $ {' '.join(cmd)}", flush=True)
    _ = subprocess.run(cmd, cwd=cwd, check=True)


def build_backend(target_platform: TargetPlatform, zstd_level: int) -> None:
    buf_bin = shutil.which("buf")
    if buf_bin is None:
        raise SystemExit("buf CLI is required to generate Python protobuf modules")

    print("--> Generating Python protobuf / Connect modules", flush=True)
    run([buf_bin, "generate", "--template", "buf.gen.python.yaml"], cwd=CORE_ROOT)
    print("--> Verifying Python backend imports", flush=True)
    run([sys.executable, "-c", "import grpc_server.main"], cwd=CORE_ROOT)

    bin_dir = CORE_ROOT / "internal" / "backend" / "binaries" / target_platform.value
    archive_path = bin_dir / "backend.tar.zst"
    nuitka_out = CORE_ROOT / "build" / "nuitka" / target_platform.value
    nuitka_out.mkdir(parents=True, exist_ok=True)

    nuitka_cmd = [
        sys.executable,
        "-m",
        "nuitka",
        "--standalone",
        "--assume-yes-for-downloads",
        f"--output-dir={nuitka_out}",
        f"--output-filename={target_platform.exe_name}",
        "--include-package=grpc_server",
        "--include-package=uvicorn",
        "--include-package=connectrpc",
        "--include-package=pyqwest",
        "--include-package=google.protobuf",
        "--include-package=ytmusicapi",
        "--include-package-data=ytmusicapi",
        "--include-package-data=certifi",
        "--nofollow-import-to=basedpyright,nodejs_wheel,pytest,unittest",
    ]
    if target_platform is TargetPlatform.WINDOWS_AMD64:
        # MSVC cl.exe hits C1002/C1060 heap exhaustion on large protobuf C modules
        # on GitHub Actions Windows runners; Zig (LLVM/clang) + bounded parallelism
        # avoids MSVC pass-2 OOM and supports Python 3.13.
        nuitka_cmd.extend(["--zig", "--lto=no", "--jobs=2"])
    nuitka_cmd.append(str(CORE_ROOT / "scripts" / "backend_entry.py"))

    print(f"--> Compiling Python backend with Nuitka (--standalone) for {target_platform.value}", flush=True)
    run(nuitka_cmd, cwd=CORE_ROOT)

    dist_dir = nuitka_out / "backend_entry.dist"
    if not dist_dir.is_dir():
        raise SystemExit(f"Expected Nuitka standalone output directory not found: {dist_dir}")

    bin_dir.mkdir(parents=True, exist_ok=True)
    for stale in ("uv", "uv.exe"):
        stale_path = bin_dir / stale
        if stale_path.exists():
            stale_path.unlink()

    print(f"--> Archiving {dist_dir} -> {archive_path} (zstd level {zstd_level})", flush=True)
    archive_dir(dist_dir, archive_path, level=zstd_level)
    size_mib = archive_path.stat().st_size / (1024 * 1024)
    print(f"--> Built {archive_path} ({size_mib:.2f} MiB)", flush=True)


class _RawCLIArgs(argparse.Namespace):
    platform: str | None = None
    zstd_level: int = 19


def parse_args() -> BuildArgs:
    parser = argparse.ArgumentParser(description=__doc__)
    _ = parser.add_argument(
        "--platform",
        choices=[p.value for p in TargetPlatform],
        default=None,
        help="Target platform (defaults to host platform)",
    )
    _ = parser.add_argument(
        "--zstd-level",
        type=int,
        default=int(os.environ.get("ZSTD_LEVEL", "19")),
        help="Zstandard compression level (default: 19)",
    )
    ns = parser.parse_args(namespace=_RawCLIArgs())
    native = detect_platform()
    if ns.platform is not None:
        target = TargetPlatform(ns.platform)
        if target is not native:
            raise SystemExit(
                f"Cannot cross-compile Nuitka backend for {target.value} on {native.value} host"
            )
    else:
        target = native
    return BuildArgs(platform=target, zstd_level=ns.zstd_level)


def main() -> None:
    args = parse_args()
    build_backend(target_platform=args.platform, zstd_level=args.zstd_level)


if __name__ == "__main__":
    main()
