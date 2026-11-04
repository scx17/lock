package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"

	"quizlock.local/server/internal/app"
	"quizlock.local/server/internal/config"
)

var version = "dev"

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("QuizLock Server " + version)
		return
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	cfg, err := config.Load(os.Args[1:])
	if err != nil {
		logger.Error("配置无效", "error", err)
		os.Exit(1)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err := app.Run(ctx, cfg, logger); err != nil {
		logger.Error("后端停止", "error", err)
		os.Exit(1)
	}
}
