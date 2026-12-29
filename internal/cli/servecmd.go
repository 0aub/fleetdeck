package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/gateway"
	"github.com/0aub/fleetdeck/internal/ui"
)

// cmdServe starts fleetdeck's HTTP gateway (REST API + OpenAPI 3.1 +
// Streamable HTTP MCP) for Meta Muse and any personal AI agent, or prints its
// OpenAPI connector schemas.
func cmdServe(args []string) error {
	_, opts, err := flags(args, "print-openapi", "openapi-github", "token-only")
	if err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	as := strings.TrimSpace(opts["as"])
	listen := strings.TrimSpace(opts["listen"])
	if listen == "" {
		listen = cfg.ListenAddr
	}
	if listen == "" {
		listen = gateway.DefaultListen
	}
	publicURL := strings.TrimSpace(opts["public-url"])
	if publicURL == "" {
		publicURL = "http://" + listen
	}

	if opts["print-openapi"] != "" {
		_, err := os.Stdout.Write(gateway.OpenAPISpec(publicURL, Version))
		return err
	}
	if opts["openapi-github"] != "" {
		if cfg.Hub == "" || !isOwnerRepo(cfg.Hub) {
			return fmt.Errorf("--openapi-github needs a GitHub hub (run `fleetdeck hub connect OWNER/REPO`)")
		}
		ctlName := as
		if ctlName == "" {
			ctlName = "muse"
		}
		_, err := os.Stdout.Write(gateway.GitHubOpenAPISpec(cfg.Hub, ctlName))
		return err
	}

	tok := strings.TrimSpace(opts["token"])
	if tok == "" {
		tok, err = gateway.EnsureToken()
		if err != nil {
			return err
		}
	}
	if opts["token-only"] != "" {
		fmt.Println(tok)
		return nil
	}

	from := "fleetdeck@" + cfg.Machine
	if as != "" {
		if cfg.Hub == "" {
			return fmt.Errorf("--as needs a hub, where controller scopes live (fleetdeck hub connect)")
		}
		from = as
	}
	ensureDaemon()

	mcpSrv := mcpServer(from, as)
	mcpSrv.AfterEach = saveScanCache
	h := gateway.Handler(gateway.Options{
		Token:       tok,
		As:          as,
		Version:     Version,
		PublicURL:   publicURL,
		MCP:         mcpSrv,
		QueueRemote: queueRequestBy,
	})

	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}

	fmt.Printf("  %s personal-agent gateway listening on %s\n", ui.Fg(ui.Green, "✓"), ui.Bold("http://"+listen))
	if as != "" {
		fmt.Printf("    %s %s\n", ui.Dim("controller scope:"), ui.Bold(as))
	}
	fmt.Printf("    %s %s\n", ui.Dim("OpenAPI 3.1 spec:"), publicURL+"/openapi.json")
	fmt.Printf("    %s %s\n", ui.Dim("Streamable MCP:  "), publicURL+"/mcp")
	fmt.Printf("    %s %s %s\n", ui.Dim("Bearer token:    "), tok, ui.Dim("("+gateway.TokenPath()+")"))
	if !isLoopbackAddr(listen) {
		fmt.Println(ui.Fg(ui.Yellow, "    bound outside localhost: put HTTPS (Tailscale Funnel or Cloudflare Tunnel) in front of it"))
	}
	fmt.Println(ui.Dim("    press Ctrl+C to stop"))

	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)
	go func() {
		<-sig
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func isLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
