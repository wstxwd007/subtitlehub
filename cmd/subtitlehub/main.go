package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/wstxwd007/subtitlehub/internal/app"
	"github.com/wstxwd007/subtitlehub/internal/server"
)

var version = "0.2.24"

func main() {
	logger := newLogger()
	if location, err := time.LoadLocation(env("TZ", "Asia/Shanghai")); err == nil {
		time.Local = location
	}
	application, err := app.Open(env("SUBTITLEHUB_DATA_DIR", "/data"), logger)
	if err != nil {
		logger.Error("启动失败", "error", err)
		os.Exit(1)
	}
	defer application.Close()

	rootContext, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	application.Start(rootContext)

	handler := server.New(application, version, logger).Handler()
	httpServer := &http.Server{
		Addr:              env("SUBTITLEHUB_LISTEN", ":19036"),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      90 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
		BaseContext: func(net.Listener) context.Context {
			return rootContext
		},
	}

	serverErrors := make(chan error, 1)
	go func() {
		logger.Info("SubtitleHub 已启动", "version", version, "listen", httpServer.Addr)
		serverErrors <- httpServer.ListenAndServe()
	}()

	select {
	case <-rootContext.Done():
		shutdownContext, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownContext); err != nil {
			logger.Error("服务关闭超时", "error", err)
		}
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			logger.Error("HTTP 服务异常退出", "error", err)
			return
		}
	}
	logger.Info("SubtitleHub 已停止")
}

func newLogger() *slog.Logger {
	level := slog.LevelInfo
	switch strings.ToLower(os.Getenv("SUBTITLEHUB_LOG_LEVEL")) {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	options := &slog.HandlerOptions{Level: level}
	if strings.EqualFold(os.Getenv("SUBTITLEHUB_LOG_FORMAT"), "json") {
		return slog.New(slog.NewJSONHandler(os.Stdout, options))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, options))
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
