package lofi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestFetchDirectoryFromMirrors(t *testing.T) {
	t.Parallel()

	failingMirror := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		http.Error(writer, "upstream failure", http.StatusInternalServerError)
	}))
	defer failingMirror.Close()

	var seenUserAgent atomic.Value
	healthyMirror := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		seenUserAgent.Store(req.Header.Get("User-Agent"))
		writer.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(req.URL.Path, "/bytag/lofi"):
			_, _ = writer.Write([]byte(`[
				{"stationuuid":"u1","name":"Lofi 24/7","url_resolved":"https://stream.example/lofi.mp3","tags":"chillout, lofi","codec":"MP3","bitrate":128,"votes":1361,"clickcount":115,"lastcheckok":1,"hls":0},
				{"stationuuid":"u2","name":"france info (lofi)","url_resolved":"https://stream.example/news.mp3","tags":"news, talk, lofi","codec":"MP3","bitrate":128,"votes":5153,"clickcount":22,"lastcheckok":1,"hls":0},
				{"stationuuid":"u3","name":"Broken Stream","url_resolved":"https://stream.example/broken.mp3","tags":"lofi","codec":"MP3","bitrate":128,"votes":500,"clickcount":20,"lastcheckok":0,"hls":0},
				{"stationuuid":"u4","name":"HLS Stream","url_resolved":"https://stream.example/hls.m3u8","tags":"lofi","codec":"AAC","bitrate":128,"votes":500,"clickcount":20,"lastcheckok":1,"hls":1},
				{"stationuuid":"u5","name":"Low Bitrate","url_resolved":"https://stream.example/low.mp3","tags":"lofi","codec":"MP3","bitrate":32,"votes":500,"clickcount":20,"lastcheckok":1,"hls":0},
				{"stationuuid":"u6","name":"Zero Votes","url_resolved":"https://stream.example/new.mp3","tags":"lofi","codec":"MP3","bitrate":128,"votes":3,"clickcount":1,"lastcheckok":1,"hls":0}
			]`))
		case strings.Contains(req.URL.Path, "/bytag/lo-fi"):
			_, _ = writer.Write([]byte(`[
				{"stationuuid":"u7","name":"Epic Jazzhop","url_resolved":"https://stream.example/jazzhop.mp3","tags":"jazz, hiphop, lo-fi","codec":"MP3","bitrate":192,"votes":240,"clickcount":5,"lastcheckok":1,"hls":0},
				{"stationuuid":"u1-dup","name":"Lofi 24/7","url_resolved":"https://stream.example/lofi.mp3/","tags":"lofi","codec":"MP3","bitrate":128,"votes":900,"clickcount":10,"lastcheckok":1,"hls":0}
			]`))
		default:
			_, _ = writer.Write([]byte(`[]`))
		}
	}))
	defer healthyMirror.Close()

	stations, err := fetchDirectoryFromMirrors(
		context.Background(),
		healthyMirror.Client(),
		[]string{failingMirror.URL, healthyMirror.URL},
	)
	if err != nil {
		t.Fatalf("fetchDirectoryFromMirrors returned error: %v", err)
	}
	if len(stations) != 2 {
		t.Fatalf("expected 2 clean stations, got %d (%+v)", len(stations), stations)
	}
	if stations[0].Name != testLofi247Name || stations[0].Votes != 1361 || stations[0].Description != testChilloutTag {
		t.Fatalf("unexpected first station: %+v", stations[0])
	}
	if stations[1].Name != "Epic Jazzhop" || stations[1].Bitrate != 192 {
		t.Fatalf("unexpected second station: %+v", stations[1])
	}
	if agent, _ := seenUserAgent.Load().(string); agent != radioBrowserUserAgent {
		t.Fatalf("User-Agent = %q, want %q", agent, radioBrowserUserAgent)
	}
}

func TestReportStationClickToMirrors(t *testing.T) {
	t.Parallel()

	var hitPath atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		hitPath.Store(req.URL.Path)
		writer.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	reportStationClickToMirrors(context.Background(), server.Client(), []string{server.URL}, "abc-123")
	if got, _ := hitPath.Load().(string); got != "/json/url/abc-123" {
		t.Fatalf("click endpoint path = %q, want %q", got, "/json/url/abc-123")
	}
}

func TestFetchDirectoryFromMirrors_BoundsSlowMirrorAndFallsBack(t *testing.T) {
	t.Parallel()

	slowMirror := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		select {
		case <-req.Context().Done():
		case <-time.After(2 * time.Second):
		}
		writer.WriteHeader(http.StatusGatewayTimeout)
	}))
	defer slowMirror.Close()

	fastMirror := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		if strings.Contains(req.URL.Path, "/bytag/lofi") {
			_, _ = writer.Write([]byte(`[
				{"stationuuid":"u-fast","name":"Fast Lofi","url_resolved":"https://stream.example/fast.mp3","tags":"lofi","codec":"MP3","bitrate":128,"votes":100,"clickcount":20,"lastcheckok":1,"hls":0}
			]`))
			return
		}
		_, _ = writer.Write([]byte(`[]`))
	}))
	defer fastMirror.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	stations, err := fetchDirectoryFromMirrors(
		ctx,
		fastMirror.Client(),
		[]string{slowMirror.URL, fastMirror.URL},
	)
	if err != nil {
		t.Fatalf("expected fallback mirror to succeed, got err=%v", err)
	}
	if len(stations) != 1 || stations[0].Name != "Fast Lofi" {
		t.Fatalf("unexpected stations from fallback mirror: %+v", stations)
	}
}

func TestFetchDirectoryFromMirrors_FetchesTagsConcurrently(t *testing.T) {
	t.Parallel()

	var inFlight atomic.Int32
	allArrived := make(chan struct{})
	var closeOnce sync.Once

	concurrentMirror := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		if int(inFlight.Add(1)) == len(radioBrowserTags) {
			closeOnce.Do(func() {
				close(allArrived)
			})
		}

		select {
		case <-allArrived:
		case <-req.Context().Done():
			http.Error(writer, "timed out waiting for concurrent tag requests", http.StatusGatewayTimeout)
			return
		}

		writer.Header().Set("Content-Type", "application/json")
		if strings.Contains(req.URL.Path, "/bytag/lofi") {
			_, _ = writer.Write([]byte(`[
				{"stationuuid":"u-conc","name":"Concurrent Lofi","url_resolved":"https://stream.example/conc.mp3","tags":"lofi","codec":"MP3","bitrate":128,"votes":200,"clickcount":20,"lastcheckok":1,"hls":0}
			]`))
			return
		}
		_, _ = writer.Write([]byte(`[]`))
	}))
	defer concurrentMirror.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	stations, err := fetchDirectoryFromMirrors(ctx, concurrentMirror.Client(), []string{concurrentMirror.URL})
	if err != nil {
		t.Fatalf("expected concurrent tag fetches to succeed, got err=%v", err)
	}
	if len(stations) != 1 || stations[0].Name != "Concurrent Lofi" {
		t.Fatalf("unexpected stations: %+v", stations)
	}
}
