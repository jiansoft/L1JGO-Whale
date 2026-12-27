package main

import (
	"os"
	"path/filepath"
	"runtime/debug"

	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/logfile"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// newLogger 建立同時輸出到視窗與日誌檔的 logger。回傳的函式在程式結束時呼叫，把日誌寫完並關檔。
// 日誌檔開不起來時只警告，伺服器仍照常啟動。
func newLogger(cfg config.LoggingConfig) (*zap.Logger, func(), error) {
	var zapCfg zap.Config
	if cfg.Format == "json" {
		zapCfg = zap.NewProductionConfig()
	} else {
		zapCfg = zap.NewDevelopmentConfig()
		zapCfg.EncoderConfig.EncodeLevel = zapcore.CapitalColorLevelEncoder
		zapCfg.EncoderConfig.EncodeTime = zapcore.TimeEncoderOfLayout("15:04:05")
		zapCfg.EncoderConfig.ConsoleSeparator = "  "
		zapCfg.DisableCaller = true
		zapCfg.DisableStacktrace = true
	}
	zapCfg.Level = zap.NewAtomicLevelAt(parseLevel(cfg.Level))
	log, err := zapCfg.Build()
	if err != nil {
		return nil, nil, err
	}
	if cfg.FileDir == "" {
		return log, func() { _ = log.Sync() }, nil
	}

	w, err := logfile.Open(cfg.FileDir, cfg.FileRetentionDays)
	if err != nil {
		log.Warn("日誌檔無法開啟，這次只顯示在視窗", zap.Error(err))
		return log, func() { _ = log.Sync() }, nil
	}
	fileCore := zapcore.NewCore(fileEncoder(cfg.Format), w, parseLevel(cfg.FileLevel))
	log = log.WithOptions(zap.WrapCore(func(console zapcore.Core) zapcore.Core {
		if fileCore.Enabled(zapcore.InfoLevel) { // 檔案裡查得到的，視窗才不顯示
			console = quietCore{console}
		}
		return zapcore.NewTee(console, fileCore)
	}))
	if err := saveCrashes(filepath.Join(cfg.FileDir, "crash.log")); err != nil {
		log.Warn("無法設定當機紀錄檔", zap.Error(err))
	}
	return log, func() {
		_ = log.Sync()
		_ = w.Close()
	}, nil
}

// parseLevel 解析日誌等級，寫錯時用 info。
func parseLevel(s string) zapcore.Level {
	level, err := zapcore.ParseLevel(s)
	if err != nil {
		return zapcore.InfoLevel
	}
	return level
}

// fileEncoder 是日誌檔的格式：有完整日期、沒有色碼。
func fileEncoder(format string) zapcore.Encoder {
	enc := zap.NewProductionEncoderConfig()
	enc.EncodeTime = zapcore.TimeEncoderOfLayout("2006-01-02 15:04:05.000")
	if format == "json" {
		return zapcore.NewJSONEncoder(enc)
	}
	enc.EncodeLevel = zapcore.CapitalLevelEncoder
	enc.ConsoleSeparator = "  "
	enc.CallerKey = zapcore.OmitKey
	return zapcore.NewConsoleEncoder(enc)
}

// saveCrashes 讓伺服器意外當掉時的錯誤內容也寫進檔案，視窗關掉後仍查得到。
func saveCrashes(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close() // SetCrashOutput 會自行複製一份檔案代碼
	return debug.SetCrashOutput(f, debug.CrashOptions{})
}

// renamedKeys 是已改名的設定，用來在警告裡直接告訴營運者新名稱。
var renamedKeys = map[string]string{
	"network.read_timeout": "network.login_timeout",
}

// warnUnknownKeys 警告設定檔裡不認得的名稱：這些設定不會生效，沒提示很難發現。
func warnUnknownKeys(log *zap.Logger, path string, keys []string) {
	for _, key := range keys {
		fields := []zap.Field{zap.String("file", path), zap.String("name", key)}
		if renamed := renamedKeys[key]; renamed != "" {
			fields = append(fields, zap.String("renamed_to", renamed))
		}
		log.Warn("設定檔有不認得的名稱，這項設定不會生效", fields...)
	}
}
