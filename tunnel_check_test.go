package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// The check has to tell this program, reached through the tunnel, apart from
// Cloudflare saying the tunnel is not there.
func TestTunnelCheckWantsThisProgram(t *testing.T) {
	const token = "c0de"
	mux := http.NewServeMux()
	mux.HandleFunc("/favicon.png", func(w http.ResponseWriter, r *http.Request) { w.Write(faviconPNG) })
	ours := httptest.NewServer(publicGate(token, mux))
	defer ours.Close()

	if err := tunnelAnswers(ours.Client(), ours.URL, token); err != nil {
		t.Errorf("this program's own listener did not count: %v", err)
	}
	if err := tunnelAnswers(ours.Client(), ours.URL, "wrong"); err == nil {
		t.Error("a refusal from the gate counted as the link working")
	}

	cloudflare := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(530)
		w.Write([]byte("error code: 1033"))
	}))
	defer cloudflare.Close()
	if err := tunnelAnswers(cloudflare.Client(), cloudflare.URL, token); err == nil {
		t.Error("Cloudflare's tunnel-not-connected page counted as the link working")
	}

	stranger := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("hello"))
	}))
	defer stranger.Close()
	if err := tunnelAnswers(stranger.Client(), stranger.URL, token); err == nil {
		t.Error("some other web server counted as the link working")
	}
}

func TestAwaitTunnelStopsWhenTheServerDoes(t *testing.T) {
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()

	stops := 0
	start := time.Now()
	_, ok := awaitTunnel(http.DefaultClient, dead.URL, "c0de", func() bool { stops++; return stops > 1 }, func(error) {})
	if ok {
		t.Fatal("a link that never answered was reported as ready")
	}
	if waited := time.Since(start); waited > 10*time.Second {
		t.Fatalf("took %s to notice the server stopping", waited)
	}
}
