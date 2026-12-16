package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	authhandler "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/auth/handler"
	authrepository "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/auth/repository"
	authservice "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/auth/service"
	mediahandler "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/media/handler"
	projecthandler "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/handler"
	projectrepository "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/repository"
	projectservice "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/service"
	teamhandler "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/team/handler"
	teamrepository "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/team/repository"
	teamservice "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/team/service"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/config"
	postgresdb "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/database/postgres"
	redisdb "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/database/redis"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/mailer"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/media"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/security"
)

// # 인증 서버 시작 기능
func main() {
	applyContainerMemoryLimit()
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	// gin은 기본이 debug 모드라 개발 외 환경에서는 release 모드로 전환해 디버그 출력과 검사를 끕니다.
	if cfg.Environment != "development" && os.Getenv(gin.EnvGinMode) == "" {
		gin.SetMode(gin.ReleaseMode)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	postgres, err := postgresdb.NewPostgres(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer postgres.Close()

	redisClient, err := redisdb.NewRedis(ctx, cfg.RedisURL)
	if err != nil {
		log.Fatal(err)
	}
	defer redisClient.Close()

	smtpSender := buildSMTPSender(cfg)
	var sender mailer.Sender = smtpSender
	inviteSender := smtpSender.TeamInvitation
	if cfg.SMTPHost == "console" {
		inviteSender = nil
		if cfg.Environment == "development" {
			sender = mailer.Console{Logger: log.Default(), PasswordResetPageURL: cfg.PasswordResetPageURL}
		}
	}
	if cfg.DiscordBotToken != "" {
		var signupDiscord interface {
			Verification(to, code string) error
		}
		if cfg.DiscordChannelID != "" {
			signupDiscord = mailer.NewDiscordSignupVerification(cfg.DiscordBotToken, cfg.DiscordChannelID)
		}
		var resetDiscord interface {
			PasswordReset(to, token string) error
		}
		if cfg.DiscordPasswordResetChannelID != "" {
			resetDiscord = mailer.NewDiscordPasswordReset(cfg.DiscordBotToken, cfg.DiscordPasswordResetChannelID, cfg.PasswordResetPageURL)
		}
		sender = mailer.DiscordSignupSender{
			Fallback: sender, SendEmail: cfg.SMTPHost != "console",
			Discord: signupDiscord, PasswordResetDiscord: resetDiscord,
		}
	}
	tokenManager := security.TokenManager{Key: cfg.JWTKey, Issuer: cfg.Issuer, Audience: cfg.Audience, TTL: cfg.AccessTTL}
	authRepository := authrepository.NewPostgresAuthRepository(postgres)
	ephemeral := redisdb.Ephemeral{Client: redisClient}
	authService := authservice.NewAuthService(authRepository, ephemeral, sender, tokenManager, cfg.CodeKey, cfg.BcryptCost, cfg.RefreshTTL)
	oauthService := authservice.NewOAuthService(authRepository, ephemeral, authService, tokenManager, cfg.RefreshTTL, cfg)
	authHandler := authhandler.NewHandlerWithOAuth(authService, oauthService, cfg)
	teamHandler := teamhandler.NewTeamHandler(teamservice.NewTeamService(teamrepository.NewPostgresRepository(postgres), inviteSender, ephemeral.Limit))
	videoStorage := media.NewVideoStorage(postgres, cfg.MediaVideoUserQuotaBytes)
	mediaStore, err := media.NewStore(cfg.MediaStorageDir, cfg.MediaMaxImageBytes, cfg.MediaMaxVideoBytes, cfg.JWTKey, videoStorage)
	if err != nil {
		log.Fatal(err)
	}
	projectRepository := projectrepository.NewPostgresRepository(postgres)
	projectHandler := projecthandler.NewProjectHandler(projectservice.NewProjectService(projectRepository), mediaStore)
	var fusionAnalysis projecthandler.FusionAnalysisUseCase
	if cfg.FusionAPIBaseURL != "" {
		checks := projectservice.FusionPreflight{Timeout: cfg.FusionPreflightTimeout, Retries: cfg.FusionPreflightRetries}
		fusionAnalysis = projectservice.NewFusionAnalysisService(projectRepository, mediaStore.OpenVideo, cfg.FusionAPIBaseURL, cfg.FusionAPIKey, cfg.FusionUploadTimeout, checks)
		log.Printf("fusion: upload_timeout=%s preflight_timeout=%s preflight_retries=%d", cfg.FusionUploadTimeout, checks.Timeout, checks.Retries)
	}
	videoUploadMiB := cfg.MediaVideoUploadMiBPerSecond
	if videoUploadMiB < 0 {
		videoUploadMiB = media.AutoVideoUploadMiBPerSecond()
	}
	mediaStore.SetVideoUploadRate(videoUploadMiB << 20)
	log.Printf("media: video upload limit %d MiB/s (0 = unlimited, GOMAXPROCS %d)", videoUploadMiB, runtime.GOMAXPROCS(0))
	mediaHandler := mediahandler.NewHandler(mediaStore, projectRepository.CanUploadVideo)
	router := newRouter(authHandler, teamHandler, projectHandler, mediaHandler, fusionAnalysis)
	if err = router.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		log.Fatal(err)
	}
	server := newHTTPServer(cfg.Address, router)

	go serve(server, stop)
	go mediaStore.RunCleanup(ctx)
	go authRepository.RunRefreshCleanup(ctx)
	<-ctx.Done()

	shutdownContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = server.Shutdown(shutdownContext)
}

// # 이메일 발송기 구성 기능
func buildSMTPSender(cfg config.Config) mailer.SMTP {
	return mailer.SMTP{
		Host:                 cfg.SMTPHost,
		Port:                 cfg.SMTPPort,
		User:                 cfg.SMTPUser,
		Password:             cfg.SMTPPassword,
		From:                 cfg.MailFrom,
		PasswordResetPageURL: cfg.PasswordResetPageURL,
		WebOrigin:            cfg.WebOrigin,
		AllowInsecure:        cfg.SMTPInsecure,
	}
}
