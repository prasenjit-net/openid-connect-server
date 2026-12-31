package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/prasenjit-net/openid-connect-server/internal/config"
	"github.com/prasenjit-net/openid-connect-server/internal/identity"
	"github.com/prasenjit-net/openid-connect-server/internal/logging"
	"github.com/prasenjit-net/openid-connect-server/internal/server"
	"github.com/prasenjit-net/openid-connect-server/internal/version"
)

var (
	devMode  bool
	portFlag int
)

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Start the HTTP server",
	RunE:  runServe,
}

func init() {
	serveCmd.Flags().BoolVar(&devMode, "dev", false, "Enable development mode and proxy UI requests to Vite")
	serveCmd.Flags().IntVarP(&portFlag, "port", "p", 0, "Override server port")
	_ = viper.BindPFlag("server.port", serveCmd.Flags().Lookup("port"))
}

func runServe(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load(viper.GetViper())
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if portFlag > 0 {
		cfg.Server.Port = portFlag
	}

	logger := logging.New(cfg.Logging)
	buildInfo := version.Current()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	store, err := identity.OpenStore(ctx, cfg.Storage.Options(cfg.Storage.DataDir))
	if err != nil {
		return err
	}
	options := server.Options{Store: store, DevMode: devMode, UIFS: uiFS}
	errCh := make(chan error, 3)
	// Receives the application once it handles requests, which is after setup
	// on a new server.
	started := make(chan *server.App, 1)
	handler, err := serveHandler(ctx, cfg, logger, buildInfo, options, started, errCh)
	if err != nil {
		return err
	}

	httpServer := &http.Server{
		Addr:         cfg.Server.Address(),
		Handler:      handler,
		ReadTimeout:  cfg.Server.ReadTimeout,
		WriteTimeout: cfg.Server.WriteTimeout,
		IdleTimeout:  cfg.Server.IdleTimeout,
	}
	go func() {
		logger.Info("starting server",
			"addr", httpServer.Addr,
			"env", cfg.App.Env,
			"dev_mode", devMode,
			"ui_proxy", cfg.UI.DevProxyURL,
		)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	var metricsServer *http.Server
	for running := true; running; {
		select {
		case app := <-started:
			metricsServer = serveMetrics(app, cfg, logger, errCh)
			go app.RunBackground(ctx)
		case err := <-errCh:
			return err
		case <-ctx.Done():
			logger.Info("shutdown signal received")
			running = false
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.Server.ShutdownTimeout)
	defer cancel()

	err = httpServer.Shutdown(shutdownCtx)
	if metricsServer != nil {
		err = errors.Join(err, metricsServer.Shutdown(shutdownCtx))
	}
	return err
}

// serveHandler returns the application, or the setup page if there are no users.
func serveHandler(ctx context.Context, cfg config.Config, logger *slog.Logger, build version.Info, options server.Options, started chan<- *server.App, errCh chan<- error) (http.Handler, error) {
	needed := false
	if cfg.Server.BrowserSetup {
		var err error
		if needed, err = server.NeedsSetup(ctx, options.Store); err != nil {
			return nil, fmt.Errorf("check for users: %w", err)
		}
	}
	if !needed {
		app, err := server.New(cfg, logger, build, options)
		if err != nil {
			return nil, err
		}
		started <- app
		return app.Handler(), nil
	}
	settings, err := newSettingsFile(viper.GetViper())
	if err != nil {
		return nil, err
	}
	setup, err := server.NewSetup(cfg, logger, build, options, settings, func(app *server.App) { started <- app })
	if err != nil {
		return nil, err
	}
	setup.LogCode()
	go func() {
		if err := setup.Watch(ctx); err != nil {
			errCh <- fmt.Errorf("start after setup: %w", err)
		}
	}()
	return setup, nil
}

// serveMetrics returns nil when metrics are off.
func serveMetrics(app *server.App, cfg config.Config, logger *slog.Logger, errCh chan<- error) *http.Server {
	handler := app.MetricsHandler()
	if handler == nil {
		return nil
	}
	metricsServer := &http.Server{
		Addr:         cfg.Metrics.Address(),
		Handler:      handler,
		ReadTimeout:  cfg.Server.ReadTimeout,
		WriteTimeout: cfg.Server.WriteTimeout,
		IdleTimeout:  cfg.Server.IdleTimeout,
	}
	go func() {
		logger.Info("serving metrics", "addr", metricsServer.Addr)
		if err := metricsServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("serve metrics: %w", err)
		}
	}()
	return metricsServer
}
