package backend

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/gofrs/flock"
	"github.com/klauspost/compress/zstd"
)

const (
	backendArchiveName    = "backend.tar.zst"
	defaultStartupTimeout = 2 * time.Minute
	windowsOS             = "windows"
)

var errMissingAssets = errors.New("embedded backend assets are missing: run 'make backend' before building")

func readEmbeddedArchive(fsys embed.FS, goos, goarch string) ([]byte, error) {
	assetPath := path.Join("binaries", fmt.Sprintf("%s_%s", goos, goarch), backendArchiveName)
	data, err := fs.ReadFile(fsys, assetPath)
	if err != nil {
		return nil, errMissingAssets
	}
	if len(data) == 0 {
		return nil, errMissingAssets
	}
	return data, nil
}

func cacheRootDir() (string, error) {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("failed to resolve user cache directory: %w", err)
	}
	root := filepath.Join(cacheDir, "yt-tracks")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", fmt.Errorf("failed to create cache directory: %w", err)
	}
	return root, nil
}

func backendEntrypoint(backendDir string) string {
	if runtime.GOOS == windowsOS {
		return filepath.Join(backendDir, "yt-tracks-backend.exe")
	}
	return filepath.Join(backendDir, "yt-tracks-backend")
}

func isBackendReady(readyMarker, entrypoint string) bool {
	if _, err := os.Stat(readyMarker); err != nil {
		return false
	}
	_, err := os.Stat(entrypoint)
	return err == nil
}

func acquireBackendLock(ctx context.Context, cacheRoot string) (*flock.Flock, error) {
	fileLock := flock.New(filepath.Join(cacheRoot, "backend.lock"))
	locked, err := fileLock.TryLockContext(ctx, 100*time.Millisecond)
	if err != nil {
		return nil, fmt.Errorf("failed to acquire backend setup lock: %w", err)
	}
	if !locked {
		return nil, errors.New("failed to acquire backend setup lock")
	}
	return fileLock, nil
}

func isRootedOrAbs(target string) bool {
	return filepath.IsAbs(target) || strings.HasPrefix(target, "/") || strings.HasPrefix(target, "\\")
}

func isWithinDir(baseDir, targetPath string) bool {
	rel, err := filepath.Rel(baseDir, targetPath)
	if err != nil {
		return false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return false
	}
	return true
}

func ensureSafeParent(realDest, targetPath string) (string, error) {
	parentDir := filepath.Dir(targetPath)
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return "", fmt.Errorf("failed to create parent dir for %s: %w", targetPath, err)
	}
	realParent, err := filepath.EvalSymlinks(parentDir)
	if err != nil {
		return "", fmt.Errorf("failed to resolve parent dir for %s: %w", targetPath, err)
	}
	if !isWithinDir(realDest, realParent) {
		return "", fmt.Errorf("unsafe symlink parent traversal in backend archive: %q", targetPath)
	}
	return realParent, nil
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (cr contextReader) Read(buf []byte) (int, error) {
	if err := cr.ctx.Err(); err != nil {
		return 0, err
	}
	return cr.r.Read(buf)
}

func extractTarZst(ctx context.Context, archiveData []byte, destDir string) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	decoder, err := zstd.NewReader(bytes.NewReader(archiveData))
	if err != nil {
		return fmt.Errorf("failed to create zstd reader: %w", err)
	}
	defer decoder.Close()

	cleanDest := filepath.Clean(destDir)
	realDest, err := filepath.EvalSymlinks(cleanDest)
	if err != nil {
		return fmt.Errorf("failed to resolve extraction root: %w", err)
	}
	tarReader := tar.NewReader(contextReader{ctx: ctx, r: decoder})

	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		header, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("failed to read tar entry: %w", err)
		}

		cleanName := filepath.Clean(header.Name)
		if cleanName == "." || cleanName == "" {
			continue
		}
		if isRootedOrAbs(header.Name) || isRootedOrAbs(cleanName) {
			return fmt.Errorf("unsafe absolute path in backend archive: %q", header.Name)
		}

		targetPath := filepath.Join(realDest, cleanName)
		if !isWithinDir(realDest, targetPath) {
			return fmt.Errorf("unsafe path traversal in backend archive: %q", header.Name)
		}

		if err := extractTarEntry(ctx, tarReader, header, realDest, targetPath); err != nil {
			return err
		}
	}

	return ctx.Err()
}

func extractTarEntry(ctx context.Context, tarReader *tar.Reader, header *tar.Header, realDest, targetPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	switch header.Typeflag {
	case tar.TypeDir:
		if _, err := ensureSafeParent(realDest, targetPath); err != nil {
			return err
		}
		if err := os.MkdirAll(targetPath, 0o755); err != nil {
			return err
		}
		realTarget, err := filepath.EvalSymlinks(targetPath)
		if err != nil {
			return fmt.Errorf("failed to resolve directory %s: %w", targetPath, err)
		}
		if !isWithinDir(realDest, realTarget) {
			return fmt.Errorf("unsafe symlink directory escape in backend archive: %q", header.Name)
		}
		return nil

	case tar.TypeReg:
		if _, err := ensureSafeParent(realDest, targetPath); err != nil {
			return err
		}
		if info, err := os.Lstat(targetPath); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to write through existing symlink: %q", header.Name)
		}
		mode := os.FileMode(header.Mode&0o777) | 0o600
		outFile, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			return fmt.Errorf("failed to create %s: %w", targetPath, err)
		}
		if _, err := io.Copy(outFile, contextReader{ctx: ctx, r: tarReader}); err != nil {
			_ = outFile.Close()
			return fmt.Errorf("failed to extract %s: %w", targetPath, err)
		}
		if err := outFile.Close(); err != nil {
			return fmt.Errorf("failed to close %s: %w", targetPath, err)
		}
		return nil

	case tar.TypeSymlink:
		return extractSymlinkEntry(header, realDest, targetPath)

	case tar.TypeLink:
		return extractHardLinkEntry(header, realDest, targetPath)

	default:
		return nil
	}
}

func extractSymlinkEntry(header *tar.Header, realDest, targetPath string) error {
	linkTarget := header.Linkname
	if isRootedOrAbs(linkTarget) {
		return fmt.Errorf("unsafe absolute symlink target in backend archive: %q", linkTarget)
	}
	realParent, err := ensureSafeParent(realDest, targetPath)
	if err != nil {
		return err
	}
	resolved := filepath.Join(realParent, linkTarget)
	if !isWithinDir(realDest, resolved) {
		return fmt.Errorf("unsafe symlink escape in backend archive: %q -> %q", header.Name, linkTarget)
	}
	_ = os.Remove(targetPath)
	if err := os.Symlink(linkTarget, targetPath); err != nil {
		return fmt.Errorf("failed to create symlink %s: %w", targetPath, err)
	}
	return nil
}

func extractHardLinkEntry(header *tar.Header, realDest, targetPath string) error {
	linkName := header.Linkname
	cleanLink := filepath.Clean(linkName)
	if isRootedOrAbs(linkName) || isRootedOrAbs(cleanLink) {
		return fmt.Errorf("unsafe absolute hardlink target in backend archive: %q", linkName)
	}
	if _, err := ensureSafeParent(realDest, targetPath); err != nil {
		return err
	}
	linkSource := filepath.Join(realDest, cleanLink)
	if !isWithinDir(realDest, linkSource) {
		return fmt.Errorf("unsafe hardlink escape in backend archive: %q -> %q", header.Name, linkName)
	}
	realSource, err := filepath.EvalSymlinks(linkSource)
	if err != nil {
		return fmt.Errorf("failed to resolve hardlink target %s: %w", linkName, err)
	}
	if !isWithinDir(realDest, realSource) {
		return fmt.Errorf("unsafe hardlink target escape in backend archive: %q -> %q", header.Name, linkName)
	}
	_ = os.Remove(targetPath)
	if err := os.Link(realSource, targetPath); err != nil {
		return fmt.Errorf("failed to create hardlink %s: %w", targetPath, err)
	}
	return nil
}

func ensureBackendReady(ctx context.Context, notify bool) (string, error) {
	archiveBytes, err := readEmbeddedArchive(embeddedBackendFS, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", err
	}

	root, err := cacheRootDir()
	if err != nil {
		return "", err
	}

	archiveHash := sha256.Sum256(archiveBytes)
	backendsRoot := filepath.Join(root, "backends")
	backendDir := filepath.Join(backendsRoot, fmt.Sprintf("%x", archiveHash[:8]))
	readyMarker := filepath.Join(backendDir, ".ready")
	entrypoint := backendEntrypoint(backendDir)

	if isBackendReady(readyMarker, entrypoint) {
		return entrypoint, nil
	}

	fileLock, err := acquireBackendLock(ctx, root)
	if err != nil {
		return "", err
	}
	defer func() {
		_ = fileLock.Unlock()
	}()

	if isBackendReady(readyMarker, entrypoint) {
		return entrypoint, nil
	}

	if notify {
		fmt.Fprintln(os.Stderr, "==> Extracting local backend runtime (first run only)...")
	}

	if err := os.MkdirAll(backendsRoot, 0o755); err != nil {
		return "", fmt.Errorf("failed to create backends cache directory: %w", err)
	}

	tmpDir, err := os.MkdirTemp(backendsRoot, "extract-*")
	if err != nil {
		return "", fmt.Errorf("failed to create temp extraction directory: %w", err)
	}
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.RemoveAll(tmpDir)
		}
	}()

	if err := extractTarZst(ctx, archiveBytes, tmpDir); err != nil {
		return "", fmt.Errorf("failed to extract embedded backend: %w", err)
	}

	if err := ctx.Err(); err != nil {
		return "", err
	}

	tmpEntrypoint := backendEntrypoint(tmpDir)
	if _, err := os.Stat(tmpEntrypoint); err != nil {
		return "", fmt.Errorf("extracted backend entrypoint is missing: %w", err)
	}
	if runtime.GOOS != windowsOS {
		if err := os.Chmod(tmpEntrypoint, 0o755); err != nil {
			return "", fmt.Errorf("failed to mark backend executable: %w", err)
		}
	}

	if err := os.WriteFile(filepath.Join(tmpDir, ".ready"), []byte("ok\n"), 0o644); err != nil {
		return "", fmt.Errorf("failed to write backend ready marker: %w", err)
	}

	if err := ctx.Err(); err != nil {
		return "", err
	}

	_ = os.RemoveAll(backendDir)
	if err := os.Rename(tmpDir, backendDir); err != nil {
		return "", fmt.Errorf("failed to finalize extracted backend: %w", err)
	}
	cleanupTmp = false

	return entrypoint, nil
}

func withDefaultStartupTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, defaultStartupTimeout)
}

func StartEmbedded(ctx context.Context) (*Backend, error) {
	prepCtx, prepCancel := withDefaultStartupTimeout(ctx)
	entrypoint, err := ensureBackendReady(prepCtx, true)
	prepCancel()
	if err != nil {
		return nil, err
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	startCtx, startCancel := withDefaultStartupTimeout(ctx)
	defer startCancel()

	return Start(startCtx, entrypoint)
}

func SetupEmbedded(ctx context.Context) error {
	fmt.Println("==> Setting up yt-tracks local backend runtime...")

	entrypoint, err := ensureBackendReady(ctx, false)
	if err != nil {
		return fmt.Errorf("setup failed: %w", err)
	}

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("setup canceled before verification: %w", err)
	}

	svcBackend, err := StartWithOutput(ctx, entrypoint, os.Stdout, os.Stderr)
	if err != nil {
		return fmt.Errorf("setup verification failed: %w", err)
	}
	defer svcBackend.Stop()

	fmt.Println("\n✓ Setup completed successfully! You can now run 'yt-tracks'.")
	return nil
}
