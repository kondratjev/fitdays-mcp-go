package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/kondratjev/fitdays-mcp-go/internal/api"
	"github.com/kondratjev/fitdays-mcp-go/internal/tools"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var version = "dev" // stamped by GoReleaser via -ldflags -X main.version=…

const instructions = `FitDays MCP server reads body-composition, food-diary and water data from the FitDays clouds.

1. SETUP: call check_auth_status first. If no account is configured, call
   setup_credentials with the FitDays email and password. Credentials persist in
   ~/.fitdays-mcp/config.json; the password is stored only as protocol digests.

2. READ: list_users, list_devices and get_account show the account. The
   measurement tools return normalized weight and body-composition data;
   get_nutrition_history and get_water_history cover the FitDays 2.0 diary;
   get_body_composition_detail adds segmental masses; get_family_overview
   compares family profiles; export_data writes CSV/JSON; get_auxiliary_history
   and get_raw_collection cover the remaining sync fields.

3. SYNC: the first read logs in and downloads up to the configured window
   (default 2200 days). Snapshots are cached for five minutes; refresh_sync
   forces a fresh download.

FitDays accounts may have migrated through FitDays+ to FitDays 2.0; backend auto
falls back only on migration/freeze/missing-account codes, and region global is
Plus-only. An account can
hold several family profiles (suid); tools use the active one unless suid is
passed. Weights are kg, heights and girths cm, body composition percent.

Over HTTP, the X-MCP-User header selects the profile; stdio uses "default".
Every tool except setup_credentials is read-only.`

func buildServer() (*api.Server, error) {
	ms := mcp.NewServer(&mcp.Implementation{Name: "fitdays-mcp", Version: version}, &mcp.ServerOptions{
		Instructions: instructions,
	})
	s, err := api.New(ms)
	if err != nil {
		return nil, err
	}
	tools.RegisterAll(s)
	return s, nil
}

func serveStdio(s *api.Server) error {
	return s.MCP().Run(context.Background(), &mcp.StdioTransport{})
}

func healthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"ok"}`))
}

func newHTTPHandler(s *api.Server) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", healthz)
	stateless := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s.MCP() }, &mcp.StreamableHTTPOptions{Stateless: true})
	mux.Handle("/mcp", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user := r.Header.Get("X-MCP-User"); user != "" {
			r = r.WithContext(api.WithUser(r.Context(), user))
		}
		stateless.ServeHTTP(w, r)
	}))
	return mux
}

func serveHTTP(s *api.Server, port int) error {
	log.Printf("FitDays MCP server listening on :%d", port)
	srv := &http.Server{
		Addr:              ":" + strconv.Itoa(port),
		Handler:           newHTTPHandler(s),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      3 * time.Minute,
		IdleTimeout:       time.Minute,
	}
	return srv.ListenAndServe()
}

func main() {
	log.SetOutput(os.Stderr)
	s, err := buildServer()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	if portStr := os.Getenv("PORT"); portStr != "" {
		port, err := strconv.Atoi(portStr)
		if err != nil {
			log.Fatalf("bad PORT %q: %v", portStr, err)
		}
		if err := serveHTTP(s, port); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
		return
	}
	if err := serveStdio(s); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
