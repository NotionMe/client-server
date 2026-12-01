package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

type mediaHeaders struct {
	contentType  string
	cacheControl string
}

var mediaTypes = map[string]mediaHeaders{
	".m3u8": {"application/vnd.apple.mpegurl", "no-cache"},
	".ts":   {"video/MP2T", "public, max-age=3600"},
	".m4s":  {"video/iso.segment", "public, max-age=3600"},
	".mp4":  {"video/mp4", "public, max-age=3600"},
	".aac":  {"audio/aac", "public, max-age=3600"},
}

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	hlsDir := flag.String("hls-dir", "hls", "directory with HLS manifests and segments")
	staticDir := flag.String("static-dir", "static", "directory with the demo player page")
	flag.Parse()

	if err := run(*addr, *hlsDir, *staticDir); err != nil {
		log.Fatalf("[SERVER] %v", err)
	}
}

func run(addr, hlsDir, staticDir string) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           newHandler(hlsDir, staticDir),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("[SERVER] Media streaming server started on http://localhost%s", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	log.Printf("[SERVER] Shutdown signal received, stopping HTTP server...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	log.Printf("[SERVER] Server stopped gracefully.")
	return nil
}

func newHandler(hlsDir, staticDir string) http.Handler {
	mux := http.NewServeMux()

	hlsHandler := withCORS(mediaHandler(http.StripPrefix("/hls/", http.FileServer(http.Dir(hlsDir)))))
	mux.Handle("/hls/", hlsHandler)

	mux.Handle("/", withCORS(http.FileServer(http.Dir(staticDir))))

	return mux
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		next.ServeHTTP(w, r)
	})
}

func mediaHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w}

		ext := strings.ToLower(path.Ext(r.URL.Path))
		contentType := "unknown"
		if mh, ok := mediaTypes[ext]; ok {
			contentType = mh.contentType
			sw.Header().Set("Content-Type", mh.contentType)
			sw.Header().Set("Cache-Control", mh.cacheControl)
		}

		next.ServeHTTP(sw, r)

		if h := sw.Header().Get("Content-Type"); h != "" {
			contentType = h
		}
		log.Printf("[HTTP] %s %s %d %s Content-Type: %s [Bytes: %d]",
			r.Method, r.URL.Path, sw.statusCode(), http.StatusText(sw.statusCode()), contentType, sw.written)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status  int32
	written int64
}

func (w *statusWriter) WriteHeader(code int) {
	atomic.CompareAndSwapInt32(&w.status, 0, int32(code))
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(b)
	w.written += int64(n)
	return n, err
}

func (w *statusWriter) statusCode() int {
	if code := atomic.LoadInt32(&w.status); code != 0 {
		return int(code)
	}
	return http.StatusOK
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
