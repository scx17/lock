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
	"quizlock.local/server/internal/collector"
	"quizlock.local/server/internal/config"
	"quizlock.local/server/internal/importer"
	"quizlock.local/server/internal/license"
	"quizlock.local/server/internal/storage"
)

var version = "dev"

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("QuizLock Server " + version)
		return
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if len(os.Args) > 1 && os.Args[1] == "license-keygen" {
		flags := flag.NewFlagSet("license-keygen", flag.ContinueOnError)
		privatePath := flags.String("private-key-file", "", "私有签发密钥路径")
		publicPath := flags.String("public-key-file", "", "构建公钥输出路径")
		err := flags.Parse(os.Args[2:])
		if err == nil {
			err = license.PrepareKeys(*privatePath, *publicPath)
		}
		if err != nil {
			logger.Error("授权密钥准备失败", "error", err)
			os.Exit(1)
		}
		fmt.Println("授权密钥已准备，私钥未输出。请使用固定公钥重新构建客户端与服务端。")
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "import-batch" {
		if err := importBatch(os.Args[2:]); err != nil {
			logger.Error("导入失败", "error", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "collect-now" {
		if err := collectNow(os.Args[2:], logger); err != nil {
			logger.Error("采集未能完成", "error", err)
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

func collectNow(args []string, logger *slog.Logger) error {
	cfg, err := config.Load(args)
	if err != nil {
		return err
	}
	if !cfg.ImportEnabled {
		return errors.New("当前配置关闭了采集")
	}
	if err := os.MkdirAll(cfg.DataDir, 0700); err != nil {
		return err
	}
	lock := flock.New(filepath.Join(cfg.DataDir, "instance.lock"))
	locked, err := lock.TryLock()
	if err != nil || !locked {
		return errors.New("请先停止使用该目录的服务，或在后台页面续跑")
	}
	defer lock.Unlock()
	store, err := storage.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer store.Close()
	worker := collector.New(store, collector.NewClient(cfg.TizhuangKey), logger)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err := worker.Tick(ctx, true); err != nil {
		return err
	}
	runs, err := collector.Runs(ctx, store)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(runs)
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
