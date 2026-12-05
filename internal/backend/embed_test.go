package backend

import (
	"archive/tar"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

const testScriptBody = "#!/bin/sh\necho ok\n"

type testTarEntry struct {
	name     string
	typeflag byte
	body     string
	linkname string
	mode     int64
}

func buildTestTarZst(t *testing.T, entries []testTarEntry) []byte {
	t.Helper()

	var buf bytes.Buffer
	encoder, err := zstd.NewWriter(&buf)
	if err != nil {
		t.Fatalf("zstd.NewWriter: %v", err)
	}
	tarWriter := tar.NewWriter(encoder)

	for _, entry := range entries {
		mode := entry.mode
		if mode == 0 {
			mode = 0o644
		}
		header := &tar.Header{
			Name:     entry.name,
			Typeflag: entry.typeflag,
			Mode:     mode,
			Size:     int64(len(entry.body)),
			Linkname: entry.linkname,
		}
		if err := tarWriter.WriteHeader(header); err != nil {
			t.Fatalf("WriteHeader(%s): %v", entry.name, err)
		}
		if entry.typeflag == tar.TypeReg {
			if _, err := tarWriter.Write([]byte(entry.body)); err != nil {
				t.Fatalf("Write(%s): %v", entry.name, err)
			}
		}
	}

	if err := tarWriter.Close(); err != nil {
		t.Fatalf("tarWriter.Close: %v", err)
	}
	if err := encoder.Close(); err != nil {
		t.Fatalf("encoder.Close: %v", err)
	}
	return buf.Bytes()
}

func TestExtractTarZstExtractsFilesSymlinksAndHardLinks(t *testing.T) {
	entries := []testTarEntry{
		{name: "yt-tracks-backend", typeflag: tar.TypeReg, body: testScriptBody, mode: 0o755},
		{name: "lib", typeflag: tar.TypeDir, mode: 0o755},
		{name: "lib/libdemo.so.1", typeflag: tar.TypeReg, body: "binary-content", mode: 0o644},
		{name: "lib/libdemo_hard.so", typeflag: tar.TypeLink, linkname: "lib/libdemo.so.1"},
	}
	if runtime.GOOS != windowsOS {
		entries = append(entries, testTarEntry{
			name:     "lib/libdemo.so",
			typeflag: tar.TypeSymlink,
			linkname: "libdemo.so.1",
		})
	}

	archive := buildTestTarZst(t, entries)
	destDir := t.TempDir()

	if err := extractTarZst(context.Background(), archive, destDir); err != nil {
		t.Fatalf("extractTarZst failed: %v", err)
	}

	gotBody, err := os.ReadFile(filepath.Join(destDir, "yt-tracks-backend"))
	if err != nil {
		t.Fatalf("read extracted entrypoint: %v", err)
	}
	if string(gotBody) != testScriptBody {
		t.Fatalf("unexpected entrypoint contents: %q", string(gotBody))
	}

	gotHard, err := os.ReadFile(filepath.Join(destDir, "lib", "libdemo_hard.so"))
	if err != nil {
		t.Fatalf("read extracted hardlink: %v", err)
	}
	if string(gotHard) != "binary-content" {
		t.Fatalf("unexpected hardlink contents: %q", string(gotHard))
	}

	if runtime.GOOS != windowsOS {
		info, err := os.Stat(filepath.Join(destDir, "yt-tracks-backend"))
		if err != nil {
			t.Fatalf("stat entrypoint: %v", err)
		}
		if info.Mode().Perm()&0o111 == 0 {
			t.Fatalf("expected executable permission on entrypoint, got %o", info.Mode().Perm())
		}

		linkTarget, err := os.Readlink(filepath.Join(destDir, "lib", "libdemo.so"))
		if err != nil {
			t.Fatalf("readlink libdemo.so: %v", err)
		}
		if linkTarget != "libdemo.so.1" {
			t.Fatalf("expected symlink target libdemo.so.1, got %q", linkTarget)
		}
	}
}

func TestExtractTarZstRejectsTraversalAndUnsafeLinks(t *testing.T) {
	cases := []struct {
		name    string
		entries []testTarEntry
	}{
		{
			name: "dotdot file traversal",
			entries: []testTarEntry{
				{name: "../escape.txt", typeflag: tar.TypeReg, body: "bad"},
			},
		},
		{
			name: "unix rooted symlink",
			entries: []testTarEntry{
				{name: "link", typeflag: tar.TypeSymlink, linkname: "/etc/passwd"},
			},
		},
		{
			name: "windows rooted symlink",
			entries: []testTarEntry{
				{name: "link", typeflag: tar.TypeSymlink, linkname: `\Windows\System32`},
			},
		},
		{
			name: "hardlink escape",
			entries: []testTarEntry{
				{name: "hard", typeflag: tar.TypeLink, linkname: "../outside"},
			},
		},
	}

	if runtime.GOOS != windowsOS {
		cases = append(cases, struct {
			name    string
			entries []testTarEntry
		}{
			name: "chained symlink escape",
			entries: []testTarEntry{
				{name: "a/b", typeflag: tar.TypeDir, mode: 0o755},
				{name: "a/b/up", typeflag: tar.TypeSymlink, linkname: "../.."},
				{name: "a/b/up/escape", typeflag: tar.TypeSymlink, linkname: "../outside"},
			},
		})
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			archive := buildTestTarZst(t, testCase.entries)
			if err := extractTarZst(context.Background(), archive, t.TempDir()); err == nil {
				t.Fatalf("expected %s to fail extraction", testCase.name)
			}
		})
	}
}

func TestExtractTarZstRespectsContextCancellation(t *testing.T) {
	archive := buildTestTarZst(t, []testTarEntry{
		{name: "yt-tracks-backend", typeflag: tar.TypeReg, body: testScriptBody, mode: 0o755},
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := extractTarZst(ctx, archive, t.TempDir()); err == nil {
		t.Fatal("expected extractTarZst to fail when context is canceled")
	}
}

func TestAcquireBackendLockSerializesAndReChecksReady(t *testing.T) {
	cacheRoot := t.TempDir()
	backendDir := filepath.Join(cacheRoot, "backends", "test")
	if err := os.MkdirAll(backendDir, 0o755); err != nil {
		t.Fatalf("mkdir backends: %v", err)
	}
	readyMarker := filepath.Join(backendDir, ".ready")
	entrypoint := backendEntrypoint(backendDir)

	firstLock, err := acquireBackendLock(context.Background(), cacheRoot)
	if err != nil {
		t.Fatalf("first acquireBackendLock failed: %v", err)
	}

	acquired := make(chan struct{})
	errCh := make(chan error, 1)
	go func() {
		secondLock, lockErr := acquireBackendLock(context.Background(), cacheRoot)
		if lockErr != nil {
			errCh <- lockErr
			return
		}
		close(acquired)
		_ = secondLock.Unlock()
	}()

	select {
	case <-acquired:
		t.Fatal("second caller acquired lock while first caller still held it")
	case lockErr := <-errCh:
		t.Fatalf("second acquireBackendLock returned error: %v", lockErr)
	case <-time.After(150 * time.Millisecond):
	}

	if err := os.WriteFile(entrypoint, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write entrypoint: %v", err)
	}
	if err := os.WriteFile(readyMarker, []byte("ok\n"), 0o644); err != nil {
		t.Fatalf("write ready marker: %v", err)
	}
	if err := firstLock.Unlock(); err != nil {
		t.Fatalf("unlock first lock: %v", err)
	}

	select {
	case <-acquired:
	case lockErr := <-errCh:
		t.Fatalf("second acquireBackendLock failed after unlock: %v", lockErr)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for second caller to acquire lock")
	}

	if !isBackendReady(readyMarker, entrypoint) {
		t.Fatal("expected isBackendReady to return true after first caller initialized runtime")
	}
}

func TestWithDefaultStartupTimeout(t *testing.T) {
	baseCtx, baseCancel := withDefaultStartupTimeout(context.Background())
	defer baseCancel()

	deadline, hasDeadline := baseCtx.Deadline()
	if !hasDeadline {
		t.Fatal("expected default startup deadline to be set")
	}
	remaining := time.Until(deadline)
	if remaining <= time.Minute || remaining > defaultStartupTimeout {
		t.Fatalf("unexpected default deadline remaining: %v", remaining)
	}

	earlier := time.Now().Add(2 * time.Second)
	shortCtx, shortCancel := context.WithDeadline(context.Background(), earlier)
	defer shortCancel()

	wrappedCtx, wrappedCancel := withDefaultStartupTimeout(shortCtx)
	defer wrappedCancel()

	gotDeadline, hasWrappedDeadline := wrappedCtx.Deadline()
	if !hasWrappedDeadline {
		t.Fatal("expected deadline on wrapped context")
	}
	if !gotDeadline.Equal(earlier) {
		t.Fatalf("expected earlier deadline %v to be preserved, got %v", earlier, gotDeadline)
	}
}

func TestCacheRootDirReturnsUserCacheDirError(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "")
	t.Setenv("LocalAppData", "")

	if _, err := cacheRootDir(); err == nil {
		t.Fatal("expected cacheRootDir() to return an error when user cache directory cannot be resolved")
	}
}
