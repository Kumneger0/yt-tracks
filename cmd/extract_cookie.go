package cmd

import (
	"cmp"
	"context"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	musicpb "github.com/kumneger0/yt-tracks/gen"
	"github.com/kumneger0/yt-tracks/internal/backend"
	"github.com/kumneger0/yt-tracks/internal/config"
	"github.com/kumneger0/yt-tracks/internal/cookie"
	ytMusicClient "github.com/kumneger0/yt-tracks/internal/yt-music-client"

	"github.com/browserutils/kooky"
	_ "github.com/browserutils/kooky/browser/all"
	"github.com/spf13/cobra"
)

var supportedBrowsers = []string{
	"chrome",
	"brave",
	"chromium",
	"edge",
	browserFirefox,
	"safari",
	"opera",
}

const (
	browserFirefox      = "firefox"
	youtubeOrigin       = "https://music.youtube.com"
	youtubeCookieDomain = ".youtube.com"
)

type browserCookieBatch struct {
	browser          string
	profile          string
	container        string
	isDefaultProfile bool
	cookies          []*kooky.Cookie
}

type browserBatchKey struct {
	browser    string
	profileKey string
	container  string
}

func profileIdentity(browser string, store kooky.CookieStore) string {
	filePath := strings.TrimSpace(store.FilePath())
	if filePath == "" {
		return store.Profile()
	}
	cleanPath := filepath.Clean(filePath)
	fileName := filepath.Base(cleanPath)
	profileDir := filepath.Dir(cleanPath)
	baseDir := filepath.Base(profileDir)
	if strings.EqualFold(browser, browserFirefox) {
		lowerFile := strings.ToLower(fileName)
		if strings.EqualFold(baseDir, "sessionstore-backups") &&
			(strings.HasSuffix(lowerFile, ".jsonlz4") || strings.HasSuffix(lowerFile, ".baklz4")) {
			return filepath.Dir(profileDir)
		}
		return profileDir
	}
	if strings.EqualFold(baseDir, "Network") && strings.EqualFold(fileName, "Cookies") {
		return filepath.Dir(profileDir)
	}
	return profileDir
}

func isAllNotExist(err error) bool {
	if err == nil {
		return false
	}
	var joinedErr interface{ Unwrap() []error }
	if errors.As(err, &joinedErr) {
		subErrs := joinedErr.Unwrap()
		if len(subErrs) == 0 {
			return false
		}
		for _, subErr := range subErrs {
			if !isAllNotExist(subErr) {
				return false
			}
		}
		return true
	}
	return errors.Is(err, os.ErrNotExist)
}

func logStoreReadError(browser, profile string, err error) {
	errType := fmt.Sprintf("%T", err)
	if isAllNotExist(err) {
		slog.Debug("skipping missing browser cookie store", "browser", browser, "profile", profile, "err_type", errType)
		return
	}
	slog.Warn("failed to read cookies from browser store", "browser", browser, "profile", profile, "err_type", errType)
}

type targetBrowserInfo struct {
	canonical string
	priority  int
}

type loginVerifier interface {
	Login(context.Context, *musicpb.LoginRequest) (*musicpb.LoginResponse, error)
}

func resolveTargetBrowsers(selectedBrowser string) ([]string, error) {
	trimmed := strings.TrimSpace(selectedBrowser)
	if trimmed == "" {
		return slices.Clone(supportedBrowsers), nil
	}
	for _, browser := range supportedBrowsers {
		if strings.EqualFold(browser, trimmed) {
			return []string{browser}, nil
		}
	}
	return nil, fmt.Errorf("unsupported browser %q; supported browsers: %s", selectedBrowser, strings.Join(supportedBrowsers, ", "))
}

func addStoreCookiesToGroups(
	browser string,
	store kooky.CookieStore,
	grouped map[browserBatchKey]*browserCookieBatch,
	orderedKeys *[]browserBatchKey,
) {
	profileKey := profileIdentity(browser, store)
	profileName := store.Profile()
	isDefault := store.IsDefaultProfile()
	seq := store.TraverseCookies(kooky.Valid, kooky.DomainHasSuffix(youtubeCookieDomain))
	for cookieItem, err := range seq {
		if err != nil {
			logStoreReadError(browser, profileName, err)
			continue
		}
		if cookieItem == nil {
			continue
		}
		key := browserBatchKey{
			browser:    browser,
			profileKey: profileKey,
			container:  cookieItem.Container,
		}
		batch, exists := grouped[key]
		if !exists {
			batch = &browserCookieBatch{
				browser:   browser,
				profile:   profileName,
				container: cookieItem.Container,
			}
			grouped[key] = batch
			*orderedKeys = append(*orderedKeys, key)
		} else if batch.profile == "" && profileName != "" {
			batch.profile = profileName
		}
		if isDefault {
			batch.isDefaultProfile = true
		}
		batch.cookies = append(batch.cookies, cookieItem)
	}
}

func collectBrowserCookieBatches(stores []kooky.CookieStore, targetBrowsers []string) []browserCookieBatch {
	targetMap := make(map[string]targetBrowserInfo, len(targetBrowsers))
	for index, browser := range targetBrowsers {
		targetMap[strings.ToLower(browser)] = targetBrowserInfo{
			canonical: browser,
			priority:  index,
		}
	}

	grouped := make(map[browserBatchKey]*browserCookieBatch)
	var orderedKeys []browserBatchKey

	for _, store := range stores {
		if info, ok := targetMap[strings.ToLower(store.Browser())]; ok {
			addStoreCookiesToGroups(info.canonical, store, grouped, &orderedKeys)
		}
		_ = store.Close()
	}

	batches := make([]browserCookieBatch, 0, len(orderedKeys))
	for _, key := range orderedKeys {
		batch := grouped[key]
		if len(batch.cookies) > 0 {
			batches = append(batches, *batch)
		}
	}

	slices.SortStableFunc(batches, func(left, right browserCookieBatch) int {
		leftPriority := targetMap[strings.ToLower(left.browser)].priority
		rightPriority := targetMap[strings.ToLower(right.browser)].priority
		if priorityCmp := cmp.Compare(leftPriority, rightPriority); priorityCmp != 0 {
			return priorityCmp
		}
		if left.isDefaultProfile != right.isDefaultProfile {
			if left.isDefaultProfile {
				return -1
			}
			return 1
		}
		if (left.container == "") != (right.container == "") {
			if left.container == "" {
				return -1
			}
			return 1
		}
		return 0
	})

	return batches
}

func formatBatchLabel(batch browserCookieBatch) string {
	switch {
	case batch.profile == "" && batch.container == "":
		return batch.browser
	case batch.container == "":
		return fmt.Sprintf("%s (%s)", batch.browser, batch.profile)
	case batch.profile == "":
		return fmt.Sprintf("%s (%s)", batch.browser, batch.container)
	default:
		return fmt.Sprintf("%s (%s / %s)", batch.browser, batch.profile, batch.container)
	}
}

func authenticateFromBatches(
	ctx context.Context,
	client loginVerifier,
	batches []browserCookieBatch,
	targetBrowsers []string,
) (browserCookieBatch, string, *musicpb.LoginResponse, error) {
	if len(batches) == 0 {
		return browserCookieBatch{}, "", nil, fmt.Errorf(
			"could not authenticate with any supported browser (%s): no YouTube cookies found",
			strings.Join(targetBrowsers, ", "),
		)
	}

	var failures []string
	for _, batch := range batches {
		label := formatBatchLabel(batch)
		authJSON, err := buildAuthJSON(batch.cookies)
		if err != nil {
			slog.Debug("skipping browser cookie batch", "browser", batch.browser, "profile", batch.profile, "err", err)
			failures = append(failures, fmt.Sprintf("%s: %v", label, err))
			continue
		}

		rpcCtx, rpcCancel := context.WithCancel(ctx)
		resp, err := client.Login(rpcCtx, &musicpb.LoginRequest{AuthJson: authJSON})
		rpcCancel()
		if ctx.Err() != nil {
			return browserCookieBatch{}, "", nil, ctx.Err()
		}
		if err != nil {
			slog.Debug("login request failed for browser cookie batch", "browser", batch.browser, "profile", batch.profile, "err", err)
			failures = append(failures, fmt.Sprintf("%s: login request failed", label))
			continue
		}
		if !resp.Authenticated {
			slog.Debug("browser cookie batch not authenticated", "browser", batch.browser, "profile", batch.profile, "err", resp.Error)
			failures = append(failures, fmt.Sprintf("%s: session not authenticated", label))
			continue
		}
		return batch, authJSON, resp, nil
	}

	return browserCookieBatch{}, "", nil, fmt.Errorf(
		"could not authenticate with any supported browser (%s); tried: %s",
		strings.Join(targetBrowsers, ", "),
		strings.Join(failures, "; "),
	)
}

func buildAuthJSON(cookies []*kooky.Cookie) (string, error) {
	var parts []string
	seen := make(map[string]bool)
	for _, c := range cookies {
		if c.Name == "" || seen[c.Name] {
			continue
		}
		seen[c.Name] = true
		parts = append(parts, fmt.Sprintf("%s=%s", c.Name, c.Value))
	}
	header := strings.Join(parts, "; ")
	var sapisid string
	for _, httpCookie := range cookies {
		if httpCookie.Name == "SAPISID" {
			sapisid = httpCookie.Value
			break
		}
		if httpCookie.Name == "__Secure-3PAPISID" && sapisid == "" {
			sapisid = httpCookie.Value
		}
	}
	if sapisid == "" {
		return "", fmt.Errorf("could not find SAPISID or __Secure-3PAPISID cookie; make sure you are logged into YouTube Music")
	}
	ts := time.Now().Unix()
	hash := fmt.Sprintf("%d %s %s", ts, sapisid, youtubeOrigin)
	sha := sha1.Sum([]byte(hash))
	auth := fmt.Sprintf("SAPISIDHASH %d_%x", ts, sha)
	headers := map[string]string{"Accept": "*/*", "Authorization": auth, "Content-Type": "application/json", "X-Goog-AuthUser": "0", "x-origin": youtubeOrigin, "Cookie": header}
	data, err := json.MarshalIndent(headers, "", "  ")
	if err != nil {
		return "", fmt.Errorf("failed to marshal auth JSON: %w", err)
	}
	return string(data), nil
}

func saveAuthJSON(authJSON string) (string, error) {
	dir := config.GetConfigDir(runtime.GOOS)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("failed to create config directory: %w", err)
	}
	path := filepath.Join(dir, "browser.json")
	if err := os.WriteFile(path, []byte(authJSON), 0600); err != nil {
		return "", fmt.Errorf("failed to write browser.json: %w", err)
	}
	if _, err := cookie.SaveCookieFile(authJSON); err != nil {
		slog.Error("failed to write cookie.txt", "err", err)
	}
	return path, nil
}

func newExtractCookieCmd() *cobra.Command {
	var selectedBrowser string
	cmd := &cobra.Command{
		Use:          "extract-cookies",
		Short:        "Extract YouTube Music cookies and verify",
		Long:         fmt.Sprintf("Extract YouTube Music authentication cookies from supported browsers (%s), verify via API, and store locally.", strings.Join(supportedBrowsers, ", ")),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			targetBrowsers, err := resolveTargetBrowsers(selectedBrowser)
			if err != nil {
				return err
			}

			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}

			appBackend, err := backend.StartEmbedded(ctx)
			if err != nil {
				return fmt.Errorf("failed to start local backend: %w", err)
			}
			defer appBackend.Stop()

			stores := kooky.FindAllCookieStores(ctx)
			batches := collectBrowserCookieBatches(stores, targetBrowsers)

			client := ytMusicClient.GetYtMusicClient(appBackend.URL())
			matchedBatch, authJSON, resp, err := authenticateFromBatches(ctx, client, batches, targetBrowsers)
			if err != nil {
				return err
			}

			path, err := saveAuthJSON(authJSON)
			if err != nil {
				return fmt.Errorf("failed to save credentials: %w", err)
			}
			label := formatBatchLabel(matchedBatch)
			if resp.UserName != "" {
				fmt.Printf("Authenticated as: %s (%s)\n", resp.UserName, label)
			} else {
				fmt.Printf("Authenticated (%s)\n", label)
			}
			fmt.Printf("Saved credentials to: %s\n", path)
			fmt.Println("Verification completed successfully.")
			return nil
		},
	}
	cmd.Flags().StringVarP(&selectedBrowser, "browser", "b", "", fmt.Sprintf("Browser to extract cookies from (%s)", strings.Join(supportedBrowsers, ", ")))
	return cmd
}
