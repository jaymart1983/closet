package main

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strings"

	closet "github.com/jaymart1983/closet"
	"github.com/jaymart1983/closet/internal/domain"
	"github.com/jaymart1983/homelab-ops/platform/pkg/auth"
	"github.com/jaymart1983/homelab-ops/platform/pkg/comms"
	"github.com/jaymart1983/homelab-ops/platform/pkg/config"
	"github.com/jaymart1983/homelab-ops/platform/pkg/db"
	"github.com/jaymart1983/homelab-ops/platform/pkg/mcp"
	"github.com/jaymart1983/homelab-ops/platform/pkg/server"
)

func setFallbackEnv(dst, src string) {
	if strings.TrimSpace(os.Getenv(dst)) == "" {
		if v := strings.TrimSpace(os.Getenv(src)); v != "" {
			_ = os.Setenv(dst, v)
		}
	}
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	// Canonical defaults & staged Unraid env var compatibility mapping.
	if strings.TrimSpace(os.Getenv("APP_SLUG")) == "" {
		_ = os.Setenv("APP_SLUG", "closet")
	}
	if strings.TrimSpace(os.Getenv("APP_NAME")) == "" {
		_ = os.Setenv("APP_NAME", "Closet")
	}
	setFallbackEnv("APP_PUBLIC_ORIGIN", "APP_ORIGIN")
	setFallbackEnv("APP_PUBLIC_ORIGIN", "APP_BASE_URL")
	setFallbackEnv("APP_PUBLIC_ORIGIN", "CLOSET_APP_URL")
	setFallbackEnv("APP_SESSION_KEY", "SESSION_SECRET")
	setFallbackEnv("GOOGLE_CLIENT_ID", "HOMELAB_GOOGLE_CLIENT_ID")
	setFallbackEnv("GOOGLE_CLIENT_SECRET", "HOMELAB_GOOGLE_CLIENT_SECRET")
	setFallbackEnv("AUTH_POLICY_TOKEN", "HUB_POLICY_TOKEN")
	setFallbackEnv("AUTH_ALLOWED_EMAILS", "AUTH_ALLOWLIST_EMAILS")
	setFallbackEnv("AUTH_ALLOW_PUBLIC_SIGNUP", "PUBLIC_SIGNUP_ENABLED")
	setFallbackEnv("MEDIA_DIR", "CLOSET_DATA_DIR")

	cfg, err := config.LoadFromEnv()
	if err != nil {
		logger.Error("invalid configuration", "err", err)
		os.Exit(1)
	}

	ctx := context.Background()
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("database connection failed", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	dataDir := strings.TrimSpace(os.Getenv("CLOSET_DATA_DIR"))
	if dataDir == "" {
		dataDir = cfg.MediaDir
	}
	if dataDir == "" {
		dataDir = "/data/closet"
	}

	storage, err := domain.NewStorage(dataDir)
	if err != nil {
		logger.Error("closet storage init failed", "err", err)
		os.Exit(1)
	}

	geminiModel := strings.TrimSpace(os.Getenv("GEMINI_MODEL"))
	if geminiModel == "" {
		geminiModel = "gemini-2.5-flash"
	}
	imageModel := strings.TrimSpace(os.Getenv("CLOSET_IMAGE_MODEL"))
	if imageModel == "" {
		imageModel = "gemini-2.5-flash-image"
	}

	domSvc := domain.NewService(pool, cfg, storage, domain.Options{
		GeminiAPIKey:     cfg.GeminiAPIKey,
		GeminiModel:      geminiModel,
		GeminiImageModel: imageModel,
		AppCommit:        strings.TrimSpace(os.Getenv("APP_COMMIT")),
		AffiliateWrapURL: strings.TrimSpace(os.Getenv("CLOSET_AFFILIATE_WRAPPER_TEMPLATE")),
	})
	domSvc.StartRoutineScheduler(ctx)
	defer domSvc.Close()

	authStore := auth.NewPostgresStore(pool)
	authSvc := auth.NewService(cfg, authStore, nil)
	defer authSvc.Close()

	// Wire transactional email/SMS OTP delivery when comms providers are configured.
	if cfg.TelnyxAPIKey != "" || cfg.ResendAPIKey != "" || cfg.SMTPHost != "" {
		commsSvc := comms.NewService(cfg, logger)
		authSvc.SetEmailSender(func(sendCtx context.Context, to, subject, body string) error {
			_, sendErr := commsSvc.Send(sendCtx, comms.OutboundMessage{
				Channel: comms.ChannelEmail,
				To:      to,
				Subject: subject,
				Body:    body,
			})
			return sendErr
		})
		if cfg.TelnyxFromNumber != "" || cfg.TwilioFromNumber != "" {
			authSvc.SetSMSSender(func(sendCtx context.Context, to, body string) error {
				_, sendErr := commsSvc.Send(sendCtx, comms.OutboundMessage{
					Channel: comms.ChannelSMS,
					To:      to,
					Body:    body,
				})
				return sendErr
			})
		}
	}

	mcpStore := mcp.NewPostgresStore(pool)
	mcpSrv := mcp.NewServer(cfg, mcpStore, authSvc, authStore)
	domSvc.RegisterMCP(mcpSrv)

	mux := http.NewServeMux()
	authSvc.RegisterRoutes(mux)
	mcpSrv.RegisterRoutes(mux)
	domSvc.RegisterRoutes(mux, authSvc)

	var webFS fs.FS
	if customWebDir := strings.TrimSpace(os.Getenv("WEB_DIR")); customWebDir != "" {
		if st, err := os.Stat(customWebDir); err == nil && st.IsDir() {
			webFS = os.DirFS(customWebDir)
		}
	}
	if webFS == nil {
		if embedded, err := closet.WebFS(); err == nil {
			webFS = embedded
		}
	}

	if err := server.ListenAndServe(ctx, server.Options{
		Config:          cfg,
		Mux:             mux,
		WebFS:           webFS,
		Logger:          logger,
		ExtraCSRFExempt: []string{"/share"},
	}); err != nil {
		logger.Error("server exited with error", "err", err)
		os.Exit(1)
	}
}
