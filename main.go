// Command marketsmcp is a self-hosted MCP server for classified-ad marketplaces.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"marketsmcp/internal/app"
)

func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func main() {
	addr := flag.String("addr", env("MARKETSMCP_ADDR", "127.0.0.1:8733"), "address for the panel and MCP; use 0.0.0.0:8733 to serve the LAN")
	data := flag.String("data", env("MARKETSMCP_DATA", "data"), "directory for config.json")
	stdio := flag.Bool("stdio", false, "speak MCP on stdin/stdout instead of serving HTTP")
	reset := flag.Bool("reset-password", false, "set a new random panel password, print it and exit")
	health := flag.Bool("health", false, "check a running server and exit (used by Docker)")
	flag.Parse()
	log.SetFlags(log.LstdFlags)

	if err := run(*addr, *data, *stdio, *reset, *health); err != nil {
		log.Fatal(err)
	}
}

func run(addr, data string, stdio, reset, health bool) error {
	if health {
		_, port, err := net.SplitHostPort(addr)
		if err != nil {
			return err
		}
		c := http.Client{Timeout: 3 * time.Second}
		res, err := c.Get("http://127.0.0.1:" + port + "/healthz")
		if err != nil {
			return err
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("health check answered HTTP %d", res.StatusCode)
		}
		return nil
	}

	cfg, password, err := app.OpenConfig(data, reset)
	if err != nil {
		return err
	}
	if password != "" {
		// stderr: in stdio mode stdout belongs to the protocol.
		fmt.Fprintf(os.Stderr, "\n  Panel password: %s\n  (shown once; run with -reset-password to get a new one)\n\n", password)
	}
	if reset {
		return nil
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	svc := app.NewService(cfg)
	if stdio {
		return svc.MCPServer("stdio").Run(ctx, &mcp.StdioTransport{})
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: svc.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(c)
	}()
	log.Printf("panel on http://%s/  MCP on http://%s/mcp", ln.Addr(), ln.Addr())
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
