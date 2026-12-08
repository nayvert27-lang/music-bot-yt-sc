package service

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/ausiankin1/music-bot/internal/model"
)

// Downloader выполняет скачивание через yt-dlp + ffmpeg.
type Downloader struct {
	timeout time.Duration
	tempDir string
	logger  *slog.Logger
}

func NewDownloader(timeout time.Duration, tempDir string, logger *slog.Logger) *Downloader {
	return &Downloader{timeout: timeout, tempDir: tempDir, logger: logger}
}

// Download скачивает трек и возвращает путь к mp3-файлу.
// Вызывающий обязан удалить файл после использования.
func (d *Downloader) Download(ctx context.Context, trackURL string) (string, error) {
	if err := os.MkdirAll(d.tempDir, 0o755); err != nil {
		return "", fmt.Errorf("mkdir temp: %w", err)
	}

	jobID := uuid.NewString()
	outTemplate := filepath.Join(d.tempDir, jobID+".%(ext)s")
	finalPath := filepath.Join(d.tempDir, jobID+".mp3")

	ctx, cancel := context.WithTimeout(ctx, d.timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "yt-dlp",
		"-x",
		"--audio-format", "mp3",
		"--audio-quality", "192K",
		"--embed-thumbnail",
		"--convert-thumbnails", "jpg",
		"--add-metadata",
		"--no-playlist",
		"--no-warnings",
		"-o", outTemplate,
		trackURL,
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		_ = os.Remove(finalPath)
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("скачивание превысило таймаут %s", d.timeout)
		}
		d.logger.Warn("yt-dlp failed", "output", string(output), "err", err)
		return "", fmt.Errorf("yt-dlp: %w", err)
	}

	if _, err := os.Stat(finalPath); err != nil {
		return "", fmt.Errorf("mp3 не найден после скачивания: %w", err)
	}
	return finalPath, nil
}

// SendFunc — колбэк для отправки готового аудио в чат.
// Возвращает file_id, либо ошибку.
type SendFunc func(ctx context.Context, task model.DownloadTask, filePath string) (string, error)

// NotifyFunc — колбэк для уведомления пользователя об ошибке.
type NotifyFunc func(task model.DownloadTask, key string)

// WorkerPool ограничивает параллельные скачивания.
type WorkerPool struct {
	tasks      chan model.DownloadTask
	downloader *Downloader
	send       SendFunc
	notify     NotifyFunc
	logger     *slog.Logger

	wg        sync.WaitGroup
	closeOnce sync.Once
}

func NewWorkerPool(
	workers, queueSize int,
	downloader *Downloader,
	send SendFunc,
	notify NotifyFunc,
	logger *slog.Logger,
) *WorkerPool {
	p := &WorkerPool{
		tasks:      make(chan model.DownloadTask, queueSize),
		downloader: downloader,
		send:       send,
		notify:     notify,
		logger:     logger,
	}
	for i := 0; i < workers; i++ {
		p.wg.Add(1)
		go p.worker(i)
	}
	return p
}

// Enqueue ставит задачу в очередь. Возвращает false, если очередь заполнена.
func (p *WorkerPool) Enqueue(task model.DownloadTask) bool {
	select {
	case p.tasks <- task:
		return true
	default:
		return false
	}
}

func (p *WorkerPool) worker(id int) {
	defer p.wg.Done()
	for task := range p.tasks {
		p.process(id, task)
	}
}

func (p *WorkerPool) process(id int, task model.DownloadTask) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	logger := p.logger.With("worker", id, "url", task.TrackURL)
	logger.Info("start download")

	path, err := p.downloader.Download(ctx, task.TrackURL)
	if err != nil {
		logger.Error("download failed", "err", err)
		p.notify(task, "dl_failed")
		return
	}
	defer func() {
		if err := os.Remove(path); err != nil {
			logger.Warn("remove temp file", "path", path, "err", err)
		}
	}()

	fileID, err := p.send(ctx, task, path)
	if err != nil {
		logger.Error("send failed", "err", err)
		p.notify(task, "send_failed")
		return
	}
	logger.Info("sent", "file_id", fileID)
}

// Shutdown закрывает очередь и ждёт завершения активных задач.
func (p *WorkerPool) Shutdown() {
	p.closeOnce.Do(func() {
		close(p.tasks)
		p.wg.Wait()
	})
}
