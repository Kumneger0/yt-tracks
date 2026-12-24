package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/browserutils/kooky"
	musicpb "github.com/kumneger0/yt-tracks/gen"
)

const (
	testBrowserChrome  = "chrome"
	testBrowserBrave   = "brave"
	testBrowserOpera   = "opera"
	testBrowserFirefox = "firefox"
	testProfileDef     = "Default"
	testProfileWork    = "Work"
	testProfileMain    = "main"
)

type yieldedCookie struct {
	cookie *kooky.Cookie
	err    error
}

type fakeCookieStore struct {
	kooky.CookieStore
	browser          string
	profile          string
	filePath         string
	isDefaultProfile bool
	items            []yieldedCookie
	closed           bool
}

func (store *fakeCookieStore) Browser() string {
	return store.browser
}

func (store *fakeCookieStore) Profile() string {
	return store.profile
}

func (store *fakeCookieStore) FilePath() string {
	return store.filePath
}

func (store *fakeCookieStore) IsDefaultProfile() bool {
	return store.isDefaultProfile
}

func (store *fakeCookieStore) Close() error {
	store.closed = true
	return nil
}

func (store *fakeCookieStore) TraverseCookies(filters ...kooky.Filter) kooky.CookieSeq {
	return func(yield func(*kooky.Cookie, error) bool) {
		for _, item := range store.items {
			if item.err != nil {
				if !yield(nil, item.err) {
					return
				}
				continue
			}
			if item.cookie == nil {
				continue
			}
			matched := true
			for _, filter := range filters {
				if !filter.Filter(item.cookie) {
					matched = false
					break
				}
			}
			if !matched {
				continue
			}
			if !yield(item.cookie, nil) {
				return
			}
		}
	}
}

type fakeLoginVerifier struct {
	responses map[string]struct {
		resp *musicpb.LoginResponse
		err  error
	}
	calls int
}

func (verifier *fakeLoginVerifier) Login(_ context.Context, req *musicpb.LoginRequest) (*musicpb.LoginResponse, error) {
	verifier.calls++
	var headers map[string]string
	if err := json.Unmarshal([]byte(req.AuthJson), &headers); err != nil {
		return nil, err
	}
	cookieHeader := headers["Cookie"]
	for key, outcome := range verifier.responses {
		if strings.Contains(cookieHeader, key) {
			return outcome.resp, outcome.err
		}
	}
	return &musicpb.LoginResponse{Authenticated: false, Error: "unmatched"}, nil
}

func validYTCookie(name, value string) *kooky.Cookie {
	return &kooky.Cookie{
		Cookie: http.Cookie{
			Domain:  ".youtube.com",
			Name:    name,
			Value:   value,
			Expires: time.Now().Add(time.Hour),
		},
	}
}

func TestResolveTargetBrowsers(t *testing.T) {
	t.Parallel()

	t.Run("empty returns all supported browsers", func(t *testing.T) {
		t.Parallel()

		got, err := resolveTargetBrowsers("")
		if err != nil {
			t.Fatalf("resolveTargetBrowsers(\"\") unexpected error: %v", err)
		}
		if !slices.Equal(got, supportedBrowsers) {
			t.Fatalf("resolveTargetBrowsers(\"\") = %v, want %v", got, supportedBrowsers)
		}
		// Ensure returned slice is a copy.
		got[0] = "mutated"
		if supportedBrowsers[0] == "mutated" {
			t.Fatalf("resolveTargetBrowsers mutated package-level supportedBrowsers")
		}
	})

	t.Run("case-insensitive and trimmed valid browser", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			input string
			want  string
		}{
			{input: "Brave", want: testBrowserBrave},
			{input: " edge ", want: "edge"},
			{input: "CHROMIUM", want: "chromium"},
			{input: testBrowserOpera, want: testBrowserOpera},
		}
		for _, testCase := range cases {
			got, err := resolveTargetBrowsers(testCase.input)
			if err != nil {
				t.Fatalf("resolveTargetBrowsers(%q) unexpected error: %v", testCase.input, err)
			}
			want := []string{testCase.want}
			if !slices.Equal(got, want) {
				t.Fatalf("resolveTargetBrowsers(%q) = %v, want %v", testCase.input, got, want)
			}
		}
	})

	t.Run("unsupported browser returns error listing supported browsers", func(t *testing.T) {
		t.Parallel()

		_, err := resolveTargetBrowsers("netscape")
		if err == nil {
			t.Fatalf("expected error for unsupported browser")
		}
		for _, browser := range supportedBrowsers {
			if !strings.Contains(err.Error(), browser) {
				t.Fatalf("error %q missing supported browser %q", err.Error(), browser)
			}
		}
	})
}

func TestCollectBrowserCookieBatches(t *testing.T) {
	t.Parallel()

	t.Run("orders by browser priority and default profile and closes all stores", func(t *testing.T) {
		t.Parallel()

		operaStore := &fakeCookieStore{
			browser:  testBrowserOpera,
			profile:  testProfileDef,
			filePath: filepath.Join("config", "opera", "Default", "Cookies"),
			items:    []yieldedCookie{{cookie: validYTCookie("SAPISID", "opera-sid")}},
		}
		lynxStore := &fakeCookieStore{
			browser:  "lynx",
			profile:  "",
			filePath: filepath.Join("home", ".lynx_cookies"),
			items:    []yieldedCookie{{cookie: validYTCookie("SAPISID", "lynx-sid")}},
		}
		chromeNonDefault := &fakeCookieStore{
			browser:          "Chrome",
			profile:          "Profile 1",
			filePath:         filepath.Join("config", "google-chrome", "Profile 1", "Cookies"),
			isDefaultProfile: false,
			items:            []yieldedCookie{{cookie: validYTCookie("SAPISID", "chrome-p1")}},
		}
		chromeDefault := &fakeCookieStore{
			browser:          testBrowserChrome,
			profile:          testProfileDef,
			filePath:         filepath.Join("config", "google-chrome", "Default", "Cookies"),
			isDefaultProfile: true,
			items:            []yieldedCookie{{cookie: validYTCookie("SAPISID", "chrome-def")}},
		}
		braveStore := &fakeCookieStore{
			browser:  testBrowserBrave,
			profile:  testProfileWork,
			filePath: filepath.Join("config", "BraveSoftware", "Brave-Browser", "Default", "Cookies"),
			items:    []yieldedCookie{{cookie: validYTCookie("SAPISID", "brave-sid")}},
		}
		chromiumStore := &fakeCookieStore{
			browser:  "chromium",
			profile:  testProfileDef,
			filePath: filepath.Join("config", "chromium", "Default", "Cookies"),
			items:    []yieldedCookie{{cookie: validYTCookie("SAPISID", "chromium-sid")}},
		}
		edgeStore := &fakeCookieStore{
			browser:  "edge",
			profile:  testProfileDef,
			filePath: filepath.Join("config", "microsoft-edge", "Default", "Cookies"),
			items:    []yieldedCookie{{cookie: validYTCookie("SAPISID", "edge-sid")}},
		}
		safariStore := &fakeCookieStore{
			browser:  "safari",
			profile:  "",
			filePath: filepath.Join("Library", "Cookies", "Cookies.binarycookies"),
			items:    []yieldedCookie{{cookie: validYTCookie("SAPISID", "safari-sid")}},
		}
		firefoxCookies := &fakeCookieStore{
			browser:          "firefox",
			profile:          testProfileMain,
			filePath:         filepath.Join("firefox", "abc.main", "cookies.sqlite"),
			isDefaultProfile: false,
			items: []yieldedCookie{
				{err: errors.New("corrupt row")},
				{cookie: validYTCookie("SID", "ff-sid")},
			},
		}
		firefoxSession := &fakeCookieStore{
			browser:          "firefox",
			profile:          testProfileMain,
			filePath:         filepath.Join("firefox", "abc.main", "sessionstore-backups", "recovery.jsonlz4"),
			isDefaultProfile: true,
			items:            []yieldedCookie{{cookie: validYTCookie("SAPISID", "ff-sapisid")}},
		}
		emptyStore := &fakeCookieStore{
			browser:  "epiphany",
			profile:  "empty",
			filePath: filepath.Join("share", "epiphany", "cookies.sqlite"),
			items:    []yieldedCookie{{cookie: validYTCookie("SAPISID", "epiphany-sid")}},
		}
		nonYTStore := &fakeCookieStore{
			browser:  testBrowserBrave,
			profile:  "NoYT",
			filePath: filepath.Join("config", "BraveSoftware", "Brave-Browser", "Profile 2", "Cookies"),
			items: []yieldedCookie{
				{cookie: &kooky.Cookie{Cookie: http.Cookie{Domain: ".example.com", Name: "SAPISID", Value: "nope", Expires: time.Now().Add(time.Hour)}}},
			},
		}

		allFakes := []*fakeCookieStore{
			operaStore, lynxStore, chromeNonDefault, chromeDefault,
			braveStore, chromiumStore, edgeStore, safariStore,
			firefoxCookies, firefoxSession, emptyStore, nonYTStore,
		}
		stores := make([]kooky.CookieStore, len(allFakes))
		for idx, fake := range allFakes {
			stores[idx] = fake
		}

		batches := collectBrowserCookieBatches(stores, supportedBrowsers)

		for _, fake := range allFakes {
			if !fake.closed {
				t.Errorf("store %s/%s was not closed", fake.browser, fake.profile)
			}
		}

		wantLabels := []string{
			"chrome (Default)",
			"chrome (Profile 1)",
			"brave (Work)",
			"chromium (Default)",
			"edge (Default)",
			"firefox (main)",
			"safari",
			"opera (Default)",
		}
		if len(batches) != len(wantLabels) {
			t.Fatalf("got %d batches, want %d", len(batches), len(wantLabels))
		}
		for idx, want := range wantLabels {
			if got := formatBatchLabel(batches[idx]); got != want {
				t.Fatalf("batch[%d] label = %q, want %q", idx, got, want)
			}
		}

		// Verify Firefox cookies and session stores were merged under the same profile.
		ffBatch := batches[5]
		if len(ffBatch.cookies) != 2 || !ffBatch.isDefaultProfile {
			t.Fatalf("expected merged firefox batch with 2 cookies and isDefaultProfile=true, got count=%d default=%v", len(ffBatch.cookies), ffBatch.isDefaultProfile)
		}
		// Verify Chrome profiles stayed isolated.
		if batches[0].cookies[0].Value != "chrome-def" || batches[1].cookies[0].Value != "chrome-p1" {
			t.Fatalf("chrome profiles were not isolated properly")
		}
	})

	t.Run("splits firefox container cookies and merges session cookies per container", func(t *testing.T) {
		t.Parallel()

		firefoxDir := filepath.Join("mozilla", "firefox", "abc.main")
		personalCookie := validYTCookie("SAPISID", "personal-sid")
		personalCookie.Container = "Personal"
		workCookie := validYTCookie("SID", "work-sid")
		workCookie.Container = testProfileWork
		workSessionCookie := validYTCookie("SAPISID", "work-sapisid")
		workSessionCookie.Container = testProfileWork
		defaultCookie := validYTCookie("SAPISID", "default-sid")

		stores := []kooky.CookieStore{
			&fakeCookieStore{
				browser:  testBrowserFirefox,
				profile:  testProfileMain,
				filePath: filepath.Join(firefoxDir, "cookies.sqlite"),
				items: []yieldedCookie{
					{cookie: personalCookie},
					{cookie: workCookie},
					{cookie: defaultCookie},
				},
			},
			&fakeCookieStore{
				browser:  testBrowserFirefox,
				profile:  testProfileMain,
				filePath: filepath.Join(firefoxDir, "sessionstore-backups", "recovery.jsonlz4"),
				items: []yieldedCookie{
					{cookie: workSessionCookie},
				},
			},
		}

		batches := collectBrowserCookieBatches(stores, []string{testBrowserFirefox})
		wantLabels := []string{
			"firefox (main)",
			"firefox (main / Personal)",
			"firefox (main / Work)",
		}
		if len(batches) != len(wantLabels) {
			t.Fatalf("got %d batches, want %d", len(batches), len(wantLabels))
		}
		for idx, want := range wantLabels {
			if got := formatBatchLabel(batches[idx]); got != want {
				t.Fatalf("batch[%d] label = %q, want %q", idx, got, want)
			}
		}
		if len(batches[2].cookies) != 2 || batches[2].cookies[0].Value != "work-sid" || batches[2].cookies[1].Value != "work-sapisid" {
			t.Fatalf("expected Work container to merge persistent and session cookies, got %v", batches[2].cookies)
		}
	})

	t.Run("keeps distinct profile directories with matching display name separate and merges Network/Cookies", func(t *testing.T) {
		t.Parallel()

		defaultDir := filepath.Join("config", "google-chrome", testProfileDef)
		profileOneDir := filepath.Join("config", "google-chrome", "Profile 1")

		stores := []kooky.CookieStore{
			&fakeCookieStore{
				browser:  testBrowserChrome,
				profile:  testProfileWork,
				filePath: filepath.Join(defaultDir, "Cookies"),
				items:    []yieldedCookie{{cookie: validYTCookie("SID", "default-sid")}},
			},
			&fakeCookieStore{
				browser:  testBrowserChrome,
				profile:  testProfileWork,
				filePath: filepath.Join(defaultDir, "Network", "Cookies"),
				items:    []yieldedCookie{{cookie: validYTCookie("SAPISID", "default-sapisid")}},
			},
			&fakeCookieStore{
				browser:  testBrowserChrome,
				profile:  testProfileWork,
				filePath: filepath.Join(profileOneDir, "Cookies"),
				items:    []yieldedCookie{{cookie: validYTCookie("SAPISID", "profile1-sapisid")}},
			},
		}

		batches := collectBrowserCookieBatches(stores, []string{testBrowserChrome})
		if len(batches) != 2 {
			t.Fatalf("got %d batches, want 2", len(batches))
		}
		if batches[0].profile != testProfileWork || batches[1].profile != testProfileWork {
			t.Fatalf("expected both batches to retain display name %q, got %q and %q", testProfileWork, batches[0].profile, batches[1].profile)
		}
		if len(batches[0].cookies) != 2 || batches[0].cookies[0].Value != "default-sid" || batches[0].cookies[1].Value != "default-sapisid" {
			t.Fatalf("expected Default/Cookies and Default/Network/Cookies to merge, got %v", batches[0].cookies)
		}
		if len(batches[1].cookies) != 1 || batches[1].cookies[0].Value != "profile1-sapisid" {
			t.Fatalf("expected Profile 1 cookies to remain isolated, got %v", batches[1].cookies)
		}
	})
}

func TestProfileIdentity(t *testing.T) {
	t.Parallel()

	chromeDir := filepath.Join("config", "google-chrome", testProfileDef)
	firefoxDir := filepath.Join("mozilla", "firefox", "abc.default")
	customNetworkDir := filepath.Join("profiles", "Network")
	customBackupDir := filepath.Join("profiles", "sessionstore-backups")

	cases := []struct {
		name    string
		browser string
		store   *fakeCookieStore
		want    string
	}{
		{
			name:    "chrome Cookies",
			browser: testBrowserChrome,
			store:   &fakeCookieStore{profile: testProfileWork, filePath: filepath.Join(chromeDir, "Cookies")},
			want:    chromeDir,
		},
		{
			name:    "chrome Network/Cookies normalizes to profile dir",
			browser: testBrowserChrome,
			store:   &fakeCookieStore{profile: testProfileWork, filePath: filepath.Join(chromeDir, "Network", "Cookies")},
			want:    chromeDir,
		},
		{
			name:    "chrome custom profile named sessionstore-backups is preserved",
			browser: testBrowserChrome,
			store:   &fakeCookieStore{profile: "backups", filePath: filepath.Join(customBackupDir, "Cookies")},
			want:    customBackupDir,
		},
		{
			name:    "firefox cookies.sqlite",
			browser: testBrowserFirefox,
			store:   &fakeCookieStore{profile: testProfileMain, filePath: filepath.Join(firefoxDir, "cookies.sqlite")},
			want:    firefoxDir,
		},
		{
			name:    "firefox sessionstore.jsonlz4",
			browser: testBrowserFirefox,
			store:   &fakeCookieStore{profile: testProfileMain, filePath: filepath.Join(firefoxDir, "sessionstore.jsonlz4")},
			want:    firefoxDir,
		},
		{
			name:    "firefox sessionstore-backups recovery.jsonlz4 normalizes to profile dir",
			browser: testBrowserFirefox,
			store:   &fakeCookieStore{profile: testProfileMain, filePath: filepath.Join(firefoxDir, "sessionstore-backups", "recovery.jsonlz4")},
			want:    firefoxDir,
		},
		{
			name:    "firefox sessionstore-backups recovery.baklz4 normalizes to profile dir",
			browser: testBrowserFirefox,
			store:   &fakeCookieStore{profile: testProfileMain, filePath: filepath.Join(firefoxDir, "sessionstore-backups", "recovery.baklz4")},
			want:    firefoxDir,
		},
		{
			name:    "firefox custom profile named Network is preserved",
			browser: testBrowserFirefox,
			store:   &fakeCookieStore{profile: "net", filePath: filepath.Join(customNetworkDir, "cookies.sqlite")},
			want:    customNetworkDir,
		},
		{
			name:    "firefox custom profile named sessionstore-backups is preserved",
			browser: testBrowserFirefox,
			store:   &fakeCookieStore{profile: "backups", filePath: filepath.Join(customBackupDir, "cookies.sqlite")},
			want:    customBackupDir,
		},
		{
			name:    "empty file path falls back to profile display name",
			browser: testBrowserChrome,
			store:   &fakeCookieStore{profile: testProfileWork, filePath: "   "},
			want:    testProfileWork,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			if got := profileIdentity(testCase.browser, testCase.store); got != testCase.want {
				t.Fatalf("profileIdentity(%q) = %q, want %q", testCase.browser, got, testCase.want)
			}
		})
	}
}

func TestIsAllNotExist(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil error", err: nil, want: false},
		{name: "direct ErrNotExist", err: os.ErrNotExist, want: true},
		{name: "wrapped ErrNotExist", err: fmt.Errorf("open cookies: %w", os.ErrNotExist), want: true},
		{name: "joined only ErrNotExist", err: errors.Join(os.ErrNotExist, fmt.Errorf("missing: %w", os.ErrNotExist)), want: true},
		{name: "sqlite query error", err: errors.New("no such table: moz_cookies"), want: false},
		{name: "permission error", err: os.ErrPermission, want: false},
		{name: "joined mixed errors", err: errors.Join(os.ErrNotExist, os.ErrPermission), want: false},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			if got := isAllNotExist(testCase.err); got != testCase.want {
				t.Fatalf("isAllNotExist(%v) = %v, want %v", testCase.err, got, testCase.want)
			}
		})
	}
}

func TestBuildAuthJSON(t *testing.T) {
	t.Parallel()

	t.Run("uses SAPISID and deduplicates cookies", func(t *testing.T) {
		t.Parallel()

		cookies := []*kooky.Cookie{
			validYTCookie("SID", "first-sid"),
			validYTCookie("SID", "duplicate-sid"),
			validYTCookie("SAPISID", "my-sapisid"),
		}
		raw, err := buildAuthJSON(cookies)
		if err != nil {
			t.Fatalf("buildAuthJSON unexpected error: %v", err)
		}
		var headers map[string]string
		if err := json.Unmarshal([]byte(raw), &headers); err != nil {
			t.Fatalf("unmarshal auth JSON: %v", err)
		}
		if !strings.HasPrefix(headers["Authorization"], "SAPISIDHASH ") {
			t.Fatalf("unexpected Authorization header: %q", headers["Authorization"])
		}
		if headers["Cookie"] != "SID=first-sid; SAPISID=my-sapisid" {
			t.Fatalf("unexpected Cookie header: %q", headers["Cookie"])
		}
	})

	t.Run("falls back to __Secure-3PAPISID", func(t *testing.T) {
		t.Parallel()

		raw, err := buildAuthJSON([]*kooky.Cookie{validYTCookie("__Secure-3PAPISID", "sec-3p")})
		if err != nil {
			t.Fatalf("buildAuthJSON unexpected error: %v", err)
		}
		if !strings.Contains(raw, "SAPISIDHASH ") {
			t.Fatalf("expected SAPISIDHASH in %q", raw)
		}
	})

	t.Run("errors when neither SAPISID nor __Secure-3PAPISID present", func(t *testing.T) {
		t.Parallel()

		_, err := buildAuthJSON([]*kooky.Cookie{validYTCookie("SID", "only-sid")})
		if err == nil {
			t.Fatalf("expected error when SAPISID cookies are missing")
		}
	})
}

func TestAuthenticateFromBatches(t *testing.T) {
	t.Parallel()

	t.Run("falls through from logged-out chrome to authenticated brave", func(t *testing.T) {
		t.Parallel()

		batches := []browserCookieBatch{
			{browser: testBrowserChrome, profile: testProfileDef, cookies: []*kooky.Cookie{validYTCookie("SAPISID", "chrome-expired")}},
			{browser: testBrowserBrave, profile: testProfileWork, cookies: []*kooky.Cookie{validYTCookie("SAPISID", "brave-valid")}},
		}
		verifier := &fakeLoginVerifier{
			responses: map[string]struct {
				resp *musicpb.LoginResponse
				err  error
			}{
				"chrome-expired": {resp: &musicpb.LoginResponse{Authenticated: false, Error: "huge raw KeyError json"}},
				"brave-valid":    {resp: &musicpb.LoginResponse{Authenticated: true, UserName: "Test User"}},
			},
		}

		matched, authJSON, resp, err := authenticateFromBatches(context.Background(), verifier, batches, supportedBrowsers)
		if err != nil {
			t.Fatalf("authenticateFromBatches unexpected error: %v", err)
		}
		if matched.browser != testBrowserBrave || matched.profile != testProfileWork {
			t.Fatalf("matched = %s (%s), want brave (Work)", matched.browser, matched.profile)
		}
		if resp.UserName != "Test User" || !strings.Contains(authJSON, "brave-valid") {
			t.Fatalf("unexpected response or auth JSON")
		}
		if verifier.calls != 2 {
			t.Fatalf("expected 2 login calls, got %d", verifier.calls)
		}
	})

	t.Run("errors cleanly when no YouTube cookies found", func(t *testing.T) {
		t.Parallel()

		verifier := &fakeLoginVerifier{}
		_, _, _, err := authenticateFromBatches(context.Background(), verifier, nil, []string{testBrowserBrave})
		if err == nil {
			t.Fatalf("expected error when no batches are provided")
		}
		if !strings.Contains(err.Error(), "no YouTube cookies found") || !strings.Contains(err.Error(), testBrowserBrave) {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("errors without leaking cookie values or raw backend error", func(t *testing.T) {
		t.Parallel()

		secretValue := "super-secret-sapisid-value"
		rawBackendErr := "KeyError: twoColumnBrowseResultsRenderer raw dump"
		batches := []browserCookieBatch{
			{browser: testBrowserChrome, profile: testProfileDef, cookies: []*kooky.Cookie{validYTCookie("SID", "only-sid")}},
			{browser: testBrowserBrave, profile: testProfileDef, cookies: []*kooky.Cookie{validYTCookie("SAPISID", secretValue)}},
			{browser: testBrowserOpera, profile: testProfileDef, cookies: []*kooky.Cookie{validYTCookie("SAPISID", "opera-rpc-err")}},
		}
		verifier := &fakeLoginVerifier{
			responses: map[string]struct {
				resp *musicpb.LoginResponse
				err  error
			}{
				secretValue:     {resp: &musicpb.LoginResponse{Authenticated: false, Error: rawBackendErr}},
				"opera-rpc-err": {err: errors.New("rpc timeout")},
			},
		}

		_, _, _, err := authenticateFromBatches(context.Background(), verifier, batches, supportedBrowsers)
		if err == nil {
			t.Fatalf("expected error when all batches fail")
		}
		errMsg := err.Error()
		if strings.Contains(errMsg, secretValue) || strings.Contains(errMsg, rawBackendErr) {
			t.Fatalf("error leaked sensitive or raw backend details: %v", errMsg)
		}
		for _, want := range []string{"chrome (Default)", "brave (Default): session not authenticated", "opera (Default): login request failed"} {
			if !strings.Contains(errMsg, want) {
				t.Fatalf("error %q missing %q", errMsg, want)
			}
		}
	})
}
