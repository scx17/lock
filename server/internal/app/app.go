package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
	"quizlock.local/server/internal/collector"
	"quizlock.local/server/internal/config"
	"quizlock.local/server/internal/license"
	"quizlock.local/server/internal/starter"
	"quizlock.local/server/internal/storage"
	"quizlock.local/server/internal/web"
)

func Run(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	if err := os.MkdirAll(cfg.DataDir, 0700); err != nil {
		return err
	}
	lock := flock.New(filepath.Join(cfg.DataDir, "instance.lock"))
	locked, err := lock.TryLock()
	if err != nil || !locked {
		return errors.New("同一数据目录已有服务运行，或无法取得目录锁")
	}
	defer lock.Unlock()
	store, err := storage.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer store.Close()
	if err := starter.Import(ctx, store); err != nil {
		return err
	}
	website, err := web.New(store, logger, cfg.TLSCert != "")
	if err != nil {
		return err
	}
	website.Licenses, err = license.NewService(store, cfg.LicensePrivateKey)
	if err != nil {
		return err
	}
	if cfg.ImportEnabled {
		worker := collector.New(store, collector.NewClient(cfg.TizhuangKey), logger)
		website.Collector = worker
		workerCtx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { defer close(done); worker.Run(workerCtx) }()
		defer func() { cancel(); <-done }()
	}
	server := &http.Server{
		Addr: cfg.Listen, Handler: website.Handler(), ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 32 << 10,
	}
	finished := make(chan struct{})
	defer close(finished)
	go func() {
		select {
		case <-ctx.Done():
			stop, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = server.Shutdown(stop)
		case <-finished:
		}
	}()
	logger.Info("后端启动", "listen", cfg.Listen, "https", cfg.TLSCert != "")
	if cfg.TLSCert != "" {
		err = server.ListenAndServeTLS(cfg.TLSCert, cfg.TLSKey)
	} else {
		err = server.ListenAndServe()
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
