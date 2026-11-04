package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/gofrs/flock"

	"quizlock.local/server/internal/app"
	"quizlock.local/server/internal/config"
	"quizlock.local/server/internal/importer"
	"quizlock.local/server/internal/storage"
)

var version = "dev"

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("QuizLock Server " + version)
		return
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if len(os.Args) > 1 && os.Args[1] == "import-batch" {
		if err := importBatch(os.Args[2:]); err != nil {
			logger.Error("导入失败", "error", err)
			os.Exit(1)
		}
		return
	}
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

func importBatch(args []string) error {
	flags := flag.NewFlagSet("import-batch", flag.ContinueOnError)
	directory := flags.String("batch", "", "原始批次目录")
	dataDir := flags.String("data-dir", config.Defaults().DataDir, "业务数据目录")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *directory == "" {
		return errors.New("必须指定 --batch 原始批次目录")
	}
	absolute, err := filepath.Abs(*dataDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absolute, 0700); err != nil {
		return err
	}
	lock := flock.New(filepath.Join(absolute, "instance.lock"))
	locked, err := lock.TryLock()
	if err != nil || !locked {
		return errors.New("请先停止使用该数据目录的服务，再执行本地导入")
	}
	defer lock.Unlock()
	store, err := storage.Open(absolute)
	if err != nil {
		return err
	}
	defer store.Close()
	result, err := importer.ImportBatch(context.Background(), store, *directory)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}
