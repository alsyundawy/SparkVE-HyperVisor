// Package main implements the sparkved control-plane daemon binary.
package main

import (
	"bufio"
	"context"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-contrib/gzip"
	"github.com/gin-contrib/requestid"
	"github.com/gin-gonic/gin"
	"github.com/sparkve/sparkved/internal/api"
	"github.com/sparkve/sparkved/internal/bootsplash"
	"github.com/sparkve/sparkved/internal/db"
	"github.com/sparkve/sparkved/internal/hypervisor"
	"github.com/sparkve/sparkved/internal/models"
	"github.com/sparkve/sparkved/internal/sdnotify"
	"github.com/sparkve/sparkved/internal/secrets"
)

const Version = api.Version

func registerEnvTokens(store *api.Store) {
	if bootstrapToken := strings.TrimSpace(os.Getenv("SPARKVE_BOOTSTRAP_TOKEN")); bootstrapToken != "" {
		if len(bootstrapToken) < 16 {
			log.Printf("WARNING: SPARKVE_BOOTSTRAP_TOKEN ignored because it is shorter than 16 characters")
		} else {
			store.RegisterToken(bootstrapToken, "env-bootstrap", models.RoleSuperAdmin)
		}
	}
	if clusterToken := strings.TrimSpace(os.Getenv("SPARKVE_CLUSTER_TOKEN")); clusterToken != "" {
		if len(clusterToken) < 16 {
			log.Printf("WARNING: SPARKVE_CLUSTER_TOKEN ignored because it is shorter than 16 characters")
		} else {
			// Least-privilege read-only role so peer nodes can serve GET /api/telemetry?local=1
			// without exposing mutating SuperAdmin permissions on the cluster token.
			store.RegisterToken(clusterToken, "cluster-peer", models.RoleAuditor)
		}
	}
}

func main() {
	addr := os.Getenv("SPARKVE_LISTEN_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	host, port, splitErr := net.SplitHostPort(addr)
	if splitErr != nil {
		log.Fatalf("invalid SPARKVE_LISTEN_ADDR (expected host:port)")
	}
	portNum, portErr := strconv.Atoi(port)
	if portErr != nil || portNum < 1 || portNum > 65535 {
		log.Fatalf("invalid SPARKVE_LISTEN_ADDR port (expected 1-65535)")
	}
	listenAddr := net.JoinHostPort(host, strconv.Itoa(portNum))

	allowedOrigin := os.Getenv("SPARKVE_CORS_ORIGIN")
	var driver hypervisor.Driver = &hypervisor.UnavailableDriver{Reason: "libvirt socket not reachable on this host"}
	sockPath := strings.TrimSpace(os.Getenv("SPARKVE_LIBVIRT_SOCKET"))
	if sockPath == "" {
		sockPath = hypervisor.DefaultLibvirtSocket
	}
	disableVhost := strings.EqualFold(strings.TrimSpace(os.Getenv("SPARKVE_DISABLE_VHOST_NET")), "true")
	var closer func() error
	if lv, err := hypervisor.NewLibvirtDriver(hypervisor.LibvirtOptions{
		SocketPath:      sockPath,
		Timeout:         5 * time.Second,
		DisableVhostNet: disableVhost,
	}); err == nil {
		driver = lv
		closer = lv.Close
		if disableVhost {
			log.Println("libvirt driver connected (vhost-net disabled)")
		} else {
			log.Println("libvirt driver connected (vhost-net enabled)")
		}
	} else {
		log.Printf("INFO: libvirt unavailable (%v); failing closed with HTTP 503 for VM ops", err)
	}
	if closer != nil {
		defer func() { _ = closer() }()
	}
	store := api.NewStore(driver)

	stateDir := strings.TrimSpace(os.Getenv("SPARKVE_STATE_DIR"))
	if stateDir != "" {
		if err := store.EnablePersistence(stateDir, os.Getenv("SPARKVE_STATE_HMAC_KEY")); err != nil {
			log.Printf("WARNING: state persistence initialization warning: %v", err)
		}
	}
	if kr, kekErr := secrets.NewKeyringFromEnv(); kekErr != nil {
		log.Printf("INFO: local secrets KEK not active (%v)", kekErr)
	} else {
		store.SetKeyring(kr)
		log.Println("local secrets KEK initialized")
	}
	dbHydrationFailed := false
	if dsn := strings.TrimSpace(os.Getenv("SPARKVE_DATABASE_URL")); dsn != "" {
		dbCtx, dbCancel := context.WithTimeout(context.Background(), 12*time.Second)
		dbClient, dbErr := db.ConnectWithRetry(dbCtx, dsn, db.RetryOptions{MaxAttempts: 3, InitialDelay: 300 * time.Millisecond, MaxDelay: 2 * time.Second, Jitter: true})
		dbCancel()
		if dbErr != nil {
			log.Println("WARNING: PostgreSQL configured but unreachable at startup")
		} else {
			schemaCtx, schemaCancel := context.WithTimeout(context.Background(), 5*time.Second)
			schemaErr := db.VerifySchemaVersion(schemaCtx, dbClient.Pool(), "0004_enterprise_iam_and_tasks")
			schemaCancel()
			if schemaErr != nil {
				strictEnv := strings.TrimSpace(os.Getenv("SPARKVE_STRICT_SCHEMA"))
				strict := strings.EqualFold(strictEnv, "true") || (strictEnv == "" && strings.EqualFold(strings.TrimSpace(os.Getenv("SPARKVE_ENV")), "production"))
				if strict {
					dbClient.Close()
					log.Fatalf("fatal: PostgreSQL schema gate failed: %v", schemaErr)
				}
				log.Printf("WARNING: PostgreSQL schema check warning: %v", schemaErr)
			}
			partCtx, partCancel := context.WithTimeout(context.Background(), 5*time.Second)
			if _, partErr := db.EnsureMonthlyPartitions(partCtx, dbClient.Pool(), time.Now().UTC()); partErr != nil {
				log.Printf("WARNING: metric_rollups partition pre-creation warning: %v", partErr)
			}
			partCancel()
			store.SetDB(dbClient)
			hydCtx, hydCancel := context.WithTimeout(context.Background(), 15*time.Second)
			if hydErr := store.HydrateFromDBStrict(hydCtx); hydErr != nil {
				dbHydrationFailed = true
				log.Printf("WARNING: PostgreSQL authoritative hydration warning: %v", hydErr)
			}
			hydCancel()
			defer dbClient.Close()
			log.Println("PostgreSQL pool connected")
		}
	}
	splashBase := stateDir
	if splashBase == "" {
		splashBase = "/var/lib/sparkve"
	}
	if _, err := bootsplash.EnsureSplashFile(filepath.Join(splashBase, "branding")); err != nil {
		log.Printf("WARNING: boot splash initialization warning: %v", err)
	} else {
		log.Printf("boot splash ready: %s", bootsplash.SplashFilename)
	}
	registerEnvTokens(store)
	if dbHydrationFailed {
		log.Println("WARNING: skipping default SuperAdmin seed because PostgreSQL hydration failed; resolve DB connectivity and restart sparkved")
	} else if store.SeedDevDefaultAdmin() {
		log.Println("WARNING: default SuperAdmin account seeded on fresh install: admin@sparkve.local / sparkve-admin (change password after first sign-in; set SPARKVE_DEV_DEFAULT_LOGIN=0 or SPARKVE_ADMIN_PASSWORD to override)")
	} else {
		userCount, envPwSet := store.AuthBootstrapStatus()
		switch {
		case envPwSet:
			log.Printf("INFO: SuperAdmin env bootstrap active (email: admin@sparkve.local via SPARKVE_ADMIN_PASSWORD in /etc/sparkve/sparkved.env); persistent users=%d", userCount)
		case userCount == 0:
			log.Println("INFO: no SuperAdmin users exist yet (SPARKVE_DEV_DEFAULT_LOGIN=0 disabled default login). Complete One-Time First-Run Setup in Web UI (POST /api/auth/setup) or set SPARKVE_ADMIN_PASSWORD in /etc/sparkve/sparkved.env.")
		}
	}

	apiMux := api.NewRouter(store)
	apiHandler := api.NewPriorityLimiterFromEnv().Wrap(apiMux)
	latencyTracker := api.NewHTTPLatencyTracker(0, 0)
	store.SetHTTPLatencyTracker(latencyTracker)
	staticFS := resolveStaticFS()
	rootHandler := buildRootHandler(apiHandler, staticFS, latencyTracker)
	handler := buildGinEngine(strings.TrimSpace(allowedOrigin), rootHandler)

	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	writerCtx, cancelWriter := context.WithCancel(context.Background())

	store.StartTelemetryLoop(ctx, 5*time.Second)
	store.StartDBWriter(writerCtx)

	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		log.Fatalf("sparkved listen error on port %d: %v", portNum, err)
	}

	go func() {
		log.Printf("sparkved v%s listening on port %d (ui=%t)", Version, portNum, staticFS != nil)
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Fatalf("sparkved server error: %v", err)
		}
	}()

	if err := sdnotify.Ready(); err != nil {
		log.Printf("WARNING: systemd READY notification failed: %v", err)
	}
	if err := sdnotify.Status("serving"); err != nil {
		log.Printf("WARNING: systemd STATUS notification failed: %v", err)
	}
	if wdInterval, ok := sdnotify.WatchdogInterval(); ok {
		half := wdInterval / 2
		if half > 0 {
			go func() {
				ticker := time.NewTicker(half)
				defer ticker.Stop()
				for {
					select {
					case <-ctx.Done():
						return
					case <-ticker.C:
						if err := sdnotify.Watchdog(); err != nil {
							log.Printf("WARNING: systemd WATCHDOG notification failed: %v", err)
						}
					}
				}
			}()
		}
	}

	<-ctx.Done()
	if err := sdnotify.Stopping(); err != nil {
		log.Printf("WARNING: systemd STOPPING notification failed: %v", err)
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("sparkved graceful shutdown error: %v", err)
	}
	cancelWriter()
	store.WaitDBWriter()
}

func resolveStaticFS() fs.FS {
	if raw := strings.TrimSpace(os.Getenv("SPARKVE_STATIC_DIR")); raw != "" {
		cleaned := filepath.Clean(raw)
		if filepath.IsAbs(cleaned) && !strings.Contains(cleaned, "..") {
			if root, err := os.OpenRoot(cleaned); err == nil {
				if info, statErr := root.Stat("."); statErr == nil && info.IsDir() {
					return root.FS()
				}
				_ = root.Close()
			}
		}
	}
	return embeddedDistFS()
}

type statusRecorder struct {
	http.ResponseWriter
	status   int
	hijacked bool
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := sr.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, http.ErrNotSupported
	}
	conn, rw, err := h.Hijack()
	if err == nil {
		sr.hijacked = true
	}
	return conn, rw, err
}

func (sr *statusRecorder) Flush() {
	if f, ok := sr.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (sr *statusRecorder) Unwrap() http.ResponseWriter {
	return sr.ResponseWriter
}

func buildRootHandler(apiHandler http.Handler, staticFS fs.FS, latency *api.HTTPLatencyTracker) http.Handler {
	instrumentedAPI := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sr := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		apiHandler.ServeHTTP(sr, r)
		code := sr.status
		if sr.hijacked {
			code = http.StatusSwitchingProtocols
		}
		routeLabel := r.Pattern
		if routeLabel == "" {
			routeLabel = r.Method + " _unmatched"
		}
		latency.Record(routeLabel, code, time.Since(start))
	})
	if staticFS == nil {
		return instrumentedAPI
	}
	fileServer := http.FileServer(http.FS(staticFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api" {
			instrumentedAPI.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		cleaned := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if cleaned == "" || cleaned == "." {
			cleaned = "index.html"
		}
		if info, err := fs.Stat(staticFS, cleaned); err == nil && !info.IsDir() {
			if strings.HasPrefix(cleaned, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else if cleaned == "index.html" {
				w.Header().Set("Cache-Control", "no-store")
			}
			fileServer.ServeHTTP(w, r)
			return
		}
		// SparkVE uses hash routing (#overview, #instances, ...); return 404 for unknown
		// non-existent paths instead of serving index.html with HTTP 200 to scanner probes.
		if cleaned != "index.html" {
			http.NotFound(w, r)
			return
		}
		raw, err := fs.ReadFile(staticFS, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(raw)
	})
}

func buildGinEngine(allowedOrigin string, rootHandler http.Handler) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	engine := gin.New()
	_ = engine.SetTrustedProxies(nil)
	engine.Use(gin.Recovery())
	engine.Use(requestid.New())
	engine.Use(securityHeadersMiddleware())
	engine.Use(accessLoggerMiddleware())
	engine.Use(gzip.Gzip(
		gzip.DefaultCompression,
		gzip.WithExcludedPaths([]string{"/api/events", "/api/terminal/ws"}),
		gzip.WithExcludedPathsRegexs([]string{`^/api/instances/[^/]+/console/ws$`}),
	))
	if allowedOrigin != "" {
		engine.Use(cors.New(cors.Config{
			AllowOrigins:  []string{allowedOrigin},
			AllowMethods:  []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
			AllowHeaders:  []string{"Authorization", "Content-Type", "X-Request-ID"},
			ExposeHeaders: []string{"X-Request-ID", "Retry-After"},
			MaxAge:        12 * time.Hour,
		}))
	}
	engine.NoRoute(gin.WrapH(rootHandler))
	return engine
}

type hijackTracker struct {
	gin.ResponseWriter
	hijacked bool
}

func (h *hijackTracker) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := h.ResponseWriter.Hijack()
	if err == nil {
		h.hijacked = true
	}
	return conn, rw, err
}

func (h *hijackTracker) Unwrap() http.ResponseWriter {
	return h.ResponseWriter
}

func accessLoggerMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		reqPath := c.Request.URL.Path
		method := c.Request.Method
		ht := &hijackTracker{ResponseWriter: c.Writer}
		c.Writer = ht
		c.Next()
		status := ht.Status()
		if ht.hijacked {
			status = http.StatusSwitchingProtocols
		}
		log.Printf("%s req_id=%q method=%s path=%q status=%d latency=%s ip=%s",
			time.Now().UTC().Format(time.RFC3339),
			requestid.Get(c),
			method,
			reqPath,
			status,
			time.Since(start).Round(time.Millisecond),
			c.ClientIP(),
		)
	}
}

func securityHeadersMiddleware() gin.HandlerFunc {
	tlsEnabled := strings.EqualFold(strings.TrimSpace(os.Getenv("SPARKVE_TLS_ENABLED")), "true")
	if tlsEnabled {
		log.Println("INFO: SPARKVE_TLS_ENABLED=true — HSTS enabled; terminate TLS at reverse proxy (e.g. Nginx) in front of sparkved")
	}
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; font-src 'self' https://fonts.gstatic.com; script-src 'self'; connect-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		if tlsEnabled {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		c.Next()
	}
}
