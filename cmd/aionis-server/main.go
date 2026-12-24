package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/aionis-ai/aionis/internal/config"
	"github.com/aionis-ai/aionis/internal/console"
	"github.com/aionis-ai/aionis/internal/orchestrator"
	"github.com/aionis-ai/aionis/internal/server"
)

func main() {
	config.Load()

	logger := initLogger()
	logger.Info("Configuration loaded", zap.String("source", "config.Load()"))

	if err := config.ValidateAuth(); err != nil {
		logger.Fatal("Invalid authentication configuration", zap.Error(err))
	}
	if err := config.ValidatePostgres(); err != nil {
		logger.Fatal("Invalid PostgreSQL configuration", zap.Error(err))
	}

	as, err := server.NewAppState(logger)
	if err != nil {
		logger.Fatal("Failed to initialize application state", zap.Error(err))
	}

	ctx := context.Background()
	if err := as.MemoryService.Initialize(ctx); err != nil {
		logger.Fatal("Failed to initialize memory service", zap.Error(err))
	}

	router := server.SetupRouter(as)

	if config.Console().Enabled {
		consoleService := console.NewConsoleService(
			as.AgentService,
			as.SessionService,
			as.UserService,
			logger,
			as.Config,
		)
		consoleService.SetupRoutes(router)
		logger.Info("Register Console enabled and configured")
	} else {
		logger.Info("Register Console disabled")
	}

	addr := fmt.Sprintf("%s:%d", config.Http().Host, config.Http().Port)
	srv := server.NewHTTPServer(addr, router)

	done := server.SetupSignalHandler(as, srv, logger)

	if err := orchestrator.SetupDefaults(ctx, as.AgentGroupService, as.SessionTypeService); err != nil {
		logger.Error("Failed to setup defaults", zap.Error(err))
	} else {
		logger.Info("Default data setup completed successfully")
	}

	if err := server.StartMCPServer(as); err != nil {
		logger.Error("Failed to start MCP server", zap.Error(err))
	}

	logger.Info("Starting Aionis server", zap.String("address", addr))
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Fatal("Failed to start server", zap.Error(err))
	}

	<-done
	logger.Info("Server shutdown complete")
}

func initLogger() *zap.Logger {
	logConfig := config.Logger()

	var cfg zap.Config
	if logConfig.Format == "json" {
		cfg = zap.NewProductionConfig()
	} else {
		cfg = zap.NewDevelopmentConfig()
	}

	switch logConfig.Level {
	case "debug":
		cfg.Level = zap.NewAtomicLevelAt(zap.DebugLevel)
	case "info":
		cfg.Level = zap.NewAtomicLevelAt(zap.InfoLevel)
	case "warn":
		cfg.Level = zap.NewAtomicLevelAt(zap.WarnLevel)
	case "error":
		cfg.Level = zap.NewAtomicLevelAt(zap.ErrorLevel)
	default:
		cfg.Level = zap.NewAtomicLevelAt(zap.InfoLevel)
	}

	cfg.EncoderConfig.TimeKey = "timestamp"
	cfg.EncoderConfig.EncodeTime = zapcore.ISO8601TimeEncoder

	logger, err := cfg.Build()
	if err != nil {
		panic(fmt.Sprintf("Failed to initialize logger: %v", err))
	}

	return logger
}
