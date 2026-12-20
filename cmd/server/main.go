package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"shaadi-seating-solver/internal/api"
	"shaadi-seating-solver/internal/notes"
	"shaadi-seating-solver/internal/service"
	"shaadi-seating-solver/internal/store"
	"shaadi-seating-solver/internal/store/awsstore"
	"shaadi-seating-solver/internal/store/memory"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	port := envOr("PORT", "8080")
	allowedOrigin := envOr("CORS_ORIGIN", "*")
	region := envOr("AWS_REGION", "ap-south-1")

	plansTable := strings.TrimSpace(os.Getenv("DDB_PLANS_TABLE"))
	jobsTable := strings.TrimSpace(os.Getenv("DDB_JOBS_TABLE"))
	bucket := strings.TrimSpace(os.Getenv("S3_PLANS_BUCKET"))
	storeMode := strings.ToLower(strings.TrimSpace(os.Getenv("STORE_MODE")))
	if storeMode == "" {
		if plansTable != "" && jobsTable != "" && bucket != "" {
			storeMode = "aws"
		} else {
			storeMode = "memory"
		}
	}

	notesProvider := strings.ToLower(strings.TrimSpace(os.Getenv("NOTES_PROVIDER")))
	if notesProvider == "" {
		if storeMode == "aws" {
			notesProvider = "bedrock"
		} else {
			notesProvider = "deterministic"
		}
	}
	bedrockModelID := envOr("BEDROCK_MODEL_ID", notes.DefaultModelID)

	var (
		repo   store.Repository
		awsCfg *aws.Config
	)

	if storeMode == "aws" || notesProvider == "bedrock" {
		cfg, err := awsconfig.LoadDefaultConfig(
			context.Background(),
			awsconfig.WithRegion(region),
			awsconfig.WithRetryMode(aws.RetryModeAdaptive),
			awsconfig.WithRetryMaxAttempts(5),
		)
		if err != nil {
			logger.Error("failed to load AWS configuration", "region", region, "error", err)
			os.Exit(1)
		}
		awsCfg = &cfg
	}

	switch storeMode {
	case "aws":
		st, err := awsstore.New(
			dynamodb.NewFromConfig(*awsCfg),
			s3.NewFromConfig(*awsCfg),
			awsstore.Config{
				PlansTable: plansTable,
				JobsTable:  jobsTable,
				Bucket:     bucket,
			},
		)
		if err != nil {
			logger.Error("failed to initialize AWS store (set DDB_PLANS_TABLE, DDB_JOBS_TABLE, S3_PLANS_BUCKET)", "error", err)
			os.Exit(1)
		}
		repo = st
	case "memory":
		repo = memory.New()
	default:
		logger.Error("unsupported STORE_MODE (expected 'aws' or 'memory')", "storeMode", storeMode)
		os.Exit(1)
	}

	svc := service.NewPlanService(repo)
	if notesProvider == "bedrock" {
		svc.SetNotesInterpreter(notes.NewBedrockInterpreter(bedrockruntime.NewFromConfig(*awsCfg), bedrockModelID))
	} else if notesProvider != "deterministic" {
		logger.Error("unsupported NOTES_PROVIDER (expected 'bedrock' or 'deterministic')", "notesProvider", notesProvider)
		os.Exit(1)
	}

	runtimeInfo := service.RuntimeInfo{
		StoreMode:     storeMode,
		NotesProvider: notesProvider,
	}
	if storeMode == "aws" || notesProvider == "bedrock" {
		runtimeInfo.AWSRegion = region
	}
	if notesProvider == "bedrock" {
		runtimeInfo.BedrockModelID = bedrockModelID
	}
	svc.SetRuntimeInfo(runtimeInfo)

	apiHandler := api.NewRouter(svc, api.RouterOptions{
		Logger:        logger,
		AllowedOrigin: allowedOrigin,
	})
	distDir := envOr("WEB_DIST_DIR", filepath.Join("web", "dist"))
	handler := withStaticSPA(apiHandler, distDir)

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("shaadi-seating-solver listening",
			"addr", srv.Addr,
			"storeMode", storeMode,
			"notesProvider", notesProvider,
			"region", runtimeInfo.AWSRegion,
			"bedrockModelId", runtimeInfo.BedrockModelID,
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-errCh:
		if err != nil {
			logger.Error("http server error", "error", err)
			os.Exit(1)
		}
	case sig := <-sigCh:
		logger.Info("shutdown signal received", "signal", sig.String())
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		if err := srv.Shutdown(ctx); err != nil {
			logger.Error("http server shutdown error", "error", err)
		}
		if err := svc.Shutdown(ctx); err != nil {
			logger.Error("background job drain error", "error", err)
		}
		logger.Info("shutdown complete")
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// withStaticSPA serves the built frontend from distDir when present on disk,
// while forwarding all /api/ routes directly to the net/http API handler.
func withStaticSPA(apiHandler http.Handler, distDir string) http.Handler {
	indexPath := filepath.Join(distDir, "index.html")
	if _, err := os.Stat(indexPath); err != nil {
		return apiHandler
	}
	fileServer := http.FileServer(http.Dir(distDir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
			apiHandler.ServeHTTP(w, r)
			return
		}
		clean := strings.TrimPrefix(filepath.Clean(r.URL.Path), string(filepath.Separator))
		if clean == "." || clean == "" {
			http.ServeFile(w, r, indexPath)
			return
		}
		candidate := filepath.Join(distDir, clean)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			fileServer.ServeHTTP(w, r)
			return
		}
		http.ServeFile(w, r, indexPath)
	})
}
