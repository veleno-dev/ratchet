package ui

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

//go:embed assets assets/fonts
var embeddedAssets embed.FS

type Options struct {
	Dir        string
	ConfigPath string
	Addr       string
	NoOpen     bool
	Version    string
}

type server struct {
	opts      Options
	assetsFS  fs.FS
	indexHTML []byte
}

func NewHandler(opts Options) (http.Handler, error) {
	if opts.Dir == "" {
		opts.Dir = "."
	}
	if opts.Version == "" {
		opts.Version = "dev"
	}
	sub, err := fs.Sub(embeddedAssets, "assets")
	if err != nil {
		return nil, fmt.Errorf("load embedded assets: %w", err)
	}
	indexHTML, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		return nil, fmt.Errorf("load index.html: %w", err)
	}
	srv := &server{
		opts:      opts,
		assetsFS:  sub,
		indexHTML: indexHTML,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", srv.handleIndex)
	mux.Handle("GET /assets/", noStoreHandler(http.StripPrefix("/assets/", http.FileServer(http.FS(sub)))))
	mux.HandleFunc("GET /api/repos", srv.handleRepos)
	mux.HandleFunc("GET /api/overview", srv.handleOverview)
	mux.HandleFunc("GET /api/diff", srv.handleDiff)
	mux.HandleFunc("GET /api/window", srv.handleWindow)
	mux.HandleFunc("GET /api/waterfall", srv.handleWaterfall)
	mux.HandleFunc("GET /api/rules", srv.handleRules)
	mux.HandleFunc("GET /api/file", srv.handleFile)
	return localhostGuard(mux), nil
}

func Serve(opts Options) error {
	handler, err := NewHandler(opts)
	if err != nil {
		return err
	}
	addr := strings.TrimSpace(opts.Addr)
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	url := "http://" + ln.Addr().String()
	meta := detectRepoMetaLight(opts.Dir)
	fmt.Fprintf(os.Stdout, "ratchet ui -> %s  (%s)\n", url, meta)
	fmt.Fprintln(os.Stdout, "press Ctrl+C to stop")
	if !opts.NoOpen {
		openBrowser(url)
	}
	httpServer := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- httpServer.Serve(ln)
	}()
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-sigCh:
		return httpServer.Close()
	}
}

func detectRepoMetaLight(dir string) string {
	absPath, err := filepath.Abs(dir)
	if err != nil {
		return filepath.Base(dir)
	}
	return filepath.Base(absPath)
}

func noStoreHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func localhostGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := strings.TrimSpace(r.Host)
		if parsed, _, err := net.SplitHostPort(host); err == nil {
			host = parsed
		}
		host = strings.Trim(strings.ToLower(host), "[]")
		if host != "127.0.0.1" && host != "localhost" && host != "::1" && !strings.HasSuffix(host, ".localhost") {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err == nil {
		go func() {
			if waitErr := cmd.Wait(); waitErr != nil {
				fmt.Fprintln(os.Stderr, "ratchet ui browser:", waitErr)
			}
		}()
	}
}
