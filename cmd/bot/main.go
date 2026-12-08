package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"gopkg.in/telebot.v3"

	"github.com/ausiankin1/music-bot/internal/config"
	"github.com/ausiankin1/music-bot/internal/handler"
	"github.com/ausiankin1/music-bot/internal/i18n"
	"github.com/ausiankin1/music-bot/internal/model"
	"github.com/ausiankin1/music-bot/internal/repository"
	"github.com/ausiankin1/music-bot/internal/search"
	"github.com/ausiankin1/music-bot/internal/service"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: cfg.SlogLevel(),
	}))
	slog.SetDefault(logger)

	rootCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// --- Postgres ---
	pool, err := repository.NewPool(rootCtx, cfg.PostgresDSN)
	if err != nil {
		return err
	}
	defer pool.Close()

	userRepo := repository.NewUserRepository(pool)
	audioRepo := repository.NewAudioCacheRepository(pool)

	// --- Redis ---
	rdb := repository.NewRedisClient(cfg.RedisAddr, cfg.RedisPassword, cfg.RedisDB)
	defer func() { _ = rdb.Close() }()
	if err := rdb.Ping(rootCtx).Err(); err != nil {
		return err
	}
	searchRepo := repository.NewSearchCache(rdb, cfg.SearchResultTTL)
	cacheRepo := repository.NewFileIDCache(audioRepo, rdb, cfg.FileIDRedisTTL)
	recogStore := repository.NewRecognitionStore(rdb, cfg.RecognitionTTL)

	// --- Telebot ---
	bot, err := telebot.NewBot(telebot.Settings{
		Token:  cfg.BotToken,
		Poller: &telebot.LongPoller{Timeout: 10 * time.Second},
		OnError: func(err error, _ telebot.Context) {
			logger.Error("telebot error", "err", err)
		},
	})
	if err != nil {
		return err
	}

	// --- MusicService ---
	ytdlp := service.NewYTDLP(cfg.SearchTimeout, logger)
	engine := search.NewEngine(ytdlp, search.NewYouTubeSuggester(), repository.NewHistoryStore(rdb, 2000), logger)
	music := service.NewMusicService(engine, userRepo, cacheRepo, searchRepo, recogStore, logger)

	// --- Downloader + WorkerPool ---
	downloader := service.NewDownloader(cfg.DownloadTimeout, cfg.TempDir, logger)

	sendAudio := func(ctx context.Context, task model.DownloadTask, filePath string) (string, error) {
		a := &telebot.Audio{
			File:      telebot.FromDisk(filePath),
			Title:     task.Title,
			Performer: task.Performer,
			Duration:  task.Duration,
			Caption:   i18n.Caption(task.Lang, cfg.BotUsername),
		}
		msg, err := bot.Send(telebot.ChatID(task.ChatID), a, telebot.ModeHTML)
		if err != nil {
			return "", err
		}
		if msg.Audio == nil {
			return "", nil
		}
		fileID := msg.Audio.FileID
		if err := music.SaveCache(ctx, &model.AudioCache{
			TrackURL:  task.TrackURL,
			TrackKey:  task.TrackKey,
			FileID:    fileID,
			Title:     task.Title,
			Performer: task.Performer,
			Duration:  task.Duration,
		}); err != nil {
			logger.Warn("save audio cache", "err", err)
		}
		music.RecordHistory(ctx, task.Performer, task.Title)
		return fileID, nil
	}
	notify := func(task model.DownloadTask, key string) {
		if _, err := bot.Send(telebot.ChatID(task.ChatID), i18n.T(task.Lang, key)); err != nil {
			logger.Warn("notify failed", "err", err)
		}
	}

	pool2 := service.NewWorkerPool(cfg.WorkerCount, cfg.WorkerQueueSize, downloader, sendAudio, notify, logger)

	// --- Handler ---
	var media *service.MediaClient
	if cfg.MediaWorkerURL != "" {
		media = service.NewMediaClient(cfg.MediaWorkerURL, cfg.MediaWorkerTimeout)
	} else {
		logger.Warn("MEDIA_WORKER_URL not set: voice recognition and Yandex Music links are disabled")
	}
	h := handler.NewBot(bot, music, pool2, media, cfg.BotUsername, logger)
	h.Register()

	// --- Запуск бота в горутине ---
	botDone := make(chan struct{})
	go func() {
		defer close(botDone)
		logger.Info("bot started", "username", bot.Me.Username)
		bot.Start()
	}()

	<-rootCtx.Done()
	logger.Info("shutdown signal received")

	// 1. Останавливаем приём апдейтов.
	bot.Stop()
	<-botDone

	// 2. Ждём завершения активных задач воркеров.
	pool2.Shutdown()

	logger.Info("shutdown complete")
	return nil
}
