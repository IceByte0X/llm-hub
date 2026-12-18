package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"llm-hub/internal/server"
	"llm-hub/internal/store"
)

type runtimeInfo struct {
	Service   string    `json:"service"`
	Addr      string    `json:"addr"`
	Port      int       `json:"port"`
	PID       int       `json:"pid"`
	StartedAt time.Time `json:"started_at"`
}

func main() {
	defaultAddr := strings.TrimSpace(os.Getenv("LLM_HUB_ADDR"))
	if defaultAddr == "" {
		defaultAddr = "127.0.0.1:8790"
	}
	addrFlag := flag.String("addr", defaultAddr, "preferred listen address (host:port)")
	strictAddr := flag.Bool("strict-addr", false, "fail instead of falling back if preferred port is occupied by another service")
	dataDirFlag := flag.String("data-dir", "", "override data directory (default: OS user config dir)")
	openBrowserFlag := flag.Bool("open", false, "open the web arcade console in the default browser on launch")
	flag.Parse()

	dataDir := *dataDirFlag
	if dataDir == "" {
		dataDir = store.DefaultDataDir()
	}

	st, err := store.New(dataDir)
	if err != nil {
		log.Fatalf("[llm-hubd] failed to initialize store: %v", err)
	}

	ln, actualAddr, actualPort, alreadyRunning, err := acquireListener(*addrFlag, *strictAddr)
	if err != nil {
		log.Fatalf("[llm-hubd] failed to bind listener: %v", err)
	}
	if alreadyRunning {
		log.Printf("[llm-hubd] existing healthy llm-hubd already running at http://%s", actualAddr)
		if *openBrowserFlag {
			openBrowser("http://" + actualAddr)
		}
		return
	}

	srv := server.New(st, actualAddr, actualPort)
	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
	}

	runtimePath := filepath.Join(dataDir, "runtime.json")
	writeRuntimeFile(runtimePath, runtimeInfo{
		Service:   "llm-hubd",
		Addr:      actualAddr,
		Port:      actualPort,
		PID:       os.Getpid(),
		StartedAt: time.Now(),
	})

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	srv.StartBackground(ctx)

	go func() {
		log.Printf("[llm-hubd] listening on http://%s (data: %s)", actualAddr, dataDir)
		if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[llm-hubd] serve error: %v", err)
		}
	}()

	if *openBrowserFlag {
		go func(url string) {
			time.Sleep(350 * time.Millisecond)
			openBrowser(url)
		}("http://" + actualAddr)
	}

	<-ctx.Done()
	log.Printf("[llm-hubd] shutting down...")
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutCtx)
	_ = os.Remove(runtimePath)
}

// acquireListener safely avoids shadowing an unrelated service on macOS (e.g. a wildcard 0.0.0.0:8790 listener)
// by probing TCP + /health before binding. If another llm-hubd is already healthy, returns alreadyRunning=true.
func acquireListener(preferred string, strict bool) (net.Listener, string, int, bool, error) {
	host, portStr, err := net.SplitHostPort(preferred)
	if err != nil {
		return nil, "", 0, false, fmt.Errorf("invalid addr %q: %w", preferred, err)
	}
	if host == "" {
		host = "127.0.0.1"
	}
	basePort, err := strconv.Atoi(portStr)
	if err != nil || basePort <= 0 {
		return nil, "", 0, false, fmt.Errorf("invalid port %q", portStr)
	}

	maxTries := 10
	if strict {
		maxTries = 1
	}

	for offset := 0; offset < maxTries; offset++ {
		port := basePort + offset
		candidate := net.JoinHostPort(host, strconv.Itoa(port))

		// Probe if anything is already accepting connections on candidate.
		if conn, dialErr := net.DialTimeout("tcp", candidate, 150*time.Millisecond); dialErr == nil {
			_ = conn.Close()
			if isHealthyLLMHub(candidate) {
				return nil, candidate, port, true, nil
			}
			log.Printf("[llm-hubd] port %s is occupied by another service; skipping", candidate)
			continue
		}

		ln, listenErr := net.Listen("tcp", candidate)
		if listenErr != nil {
			log.Printf("[llm-hubd] could not listen on %s: %v", candidate, listenErr)
			continue
		}
		if offset > 0 {
			log.Printf("[llm-hubd] preferred port %d occupied by another service; bound fallback http://%s", basePort, candidate)
		}
		return ln, candidate, port, false, nil
	}

	return nil, "", 0, false, fmt.Errorf("unable to bind any port starting at %s", preferred)
}

func isHealthyLLMHub(addr string) bool {
	c := &http.Client{Timeout: 600 * time.Millisecond}
	resp, err := c.Get("http://" + addr + "/health")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var payload struct {
		Service string `json:"service"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return false
	}
	return payload.Service == "llm-hubd"
}

func writeRuntimeFile(path string, info runtimeInfo) {
	b, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err == nil {
		_ = os.Rename(tmp, path)
	}
}

func openBrowser(u string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	case "darwin":
		cmd = exec.Command("open", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	_ = cmd.Start()
}
