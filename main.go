// Command forgejo-mcp is an MCP server for Forgejo and Gitea, over stdio or HTTP.
package main

import (
	"context"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/mark3labs/mcp-go/server"
)

const version = "0.2.0"

// localOnly refuses browser requests and foreign Host headers, so a web page
// cannot use the token through this port.
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if r.Header.Get("Origin") != "" || (host != "127.0.0.1" && host != "localhost") {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func main() {
	addr := flag.String("http", "", "serve Streamable HTTP on this loopback address instead of stdio")
	flag.Parse()

	base := os.Getenv("FORGEJO_URL")
	if base == "" {
		base = "https://git.breadway.dev"
	}
	token := os.Getenv("FORGEJO_TOKEN")
	if token == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			log.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(home, ".config/forgejo/token"))
		if err != nil {
			log.Fatalf("no FORGEJO_TOKEN set: %v", err)
		}
		token = strings.TrimSpace(string(b))
	}

	s := server.NewMCPServer("forgejo-mcp", version,
		server.WithToolCapabilities(false), server.WithRecovery())
	addTools(s, newClient(base, token))

	if *addr == "" {
		if err := server.ServeStdio(s); err != nil {
			log.Fatal(err)
		}
		return
	}

	if host, _, err := net.SplitHostPort(*addr); err != nil || (host != "127.0.0.1" && host != "localhost") {
		log.Fatalf("-http must be a loopback address, got %q", *addr)
	}
	mux := http.NewServeMux()
	mux.Handle("/mcp", server.NewStreamableHTTPServer(s, server.WithStateLess(true)))
	srv := &http.Server{Addr: *addr, Handler: localOnly(mux), ReadHeaderTimeout: 10 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		srv.Close()
	}()
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
