// Package gormx 提供 gorm 与 slog 的桥接：SlogLogger 实现 gorm logger.Interface，
// 使 gorm 日志统一走应用的 slog（级别、输出目的地由应用侧 slogx 控制）。
package gormx

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Options 控制 SlogLogger 行为。
type Options struct {
	// SlowThreshold 慢查询阈值，超过则以 Warn 输出；0 表示不检测。
	SlowThreshold time.Duration
	// Level gorm 日志级别（logger.Silent/Error/Warn/Info），默认 Info。
	// 仅在 Info 级时 Trace 才输出正常 SQL（debug 级）。
	Level logger.LogLevel
	// IgnoreRecordNotFoundError 为 true 时，ErrRecordNotFound 不按错误输出。
	IgnoreRecordNotFoundError bool
}

// SlogLogger 将 gorm 日志转发到 slog。
type SlogLogger struct {
	log *slog.Logger
	opt Options
}

// New 创建 SlogLogger；log 为 nil 时使用 slog.Default()。
func New(log *slog.Logger, opt Options) *SlogLogger {
	if log == nil {
		log = slog.Default()
	}
	if opt.Level == 0 {
		opt.Level = logger.Info
	}
	return &SlogLogger{log: log, opt: opt}
}

// LogMode 实现 logger.Interface，返回调整级别后的副本。
func (l *SlogLogger) LogMode(level logger.LogLevel) logger.Interface {
	cp := *l
	cp.opt.Level = level
	return &cp
}

func (l *SlogLogger) Info(ctx context.Context, msg string, args ...interface{}) {
	if l.opt.Level >= logger.Info {
		l.log.InfoContext(ctx, fmt.Sprintf(msg, args...))
	}
}

func (l *SlogLogger) Warn(ctx context.Context, msg string, args ...interface{}) {
	if l.opt.Level >= logger.Warn {
		l.log.WarnContext(ctx, fmt.Sprintf(msg, args...))
	}
}

func (l *SlogLogger) Error(ctx context.Context, msg string, args ...interface{}) {
	if l.opt.Level >= logger.Error {
		l.log.ErrorContext(ctx, fmt.Sprintf(msg, args...))
	}
}

// Trace 记录单条 SQL：出错按 Error、慢查询按 Warn、正常 SQL 按 Debug
// （正常 SQL 量大，只在 slog debug 级可见，避免刷屏）。
func (l *SlogLogger) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	if l.opt.Level == logger.Silent {
		return
	}
	elapsed := time.Since(begin)
	sql, rows := fc()

	if err != nil && l.opt.Level >= logger.Error {
		if errors.Is(err, gorm.ErrRecordNotFound) && l.opt.IgnoreRecordNotFoundError {
			return
		}
		l.log.ErrorContext(ctx, "gorm sql error",
			"error", err, "elapsed", elapsed, "rows", rows, "sql", sql)
		return
	}
	if l.opt.SlowThreshold > 0 && elapsed > l.opt.SlowThreshold && l.opt.Level >= logger.Warn {
		l.log.WarnContext(ctx, "gorm slow sql",
			"threshold", l.opt.SlowThreshold, "elapsed", elapsed, "rows", rows, "sql", sql)
		return
	}
	if l.opt.Level >= logger.Info {
		l.log.DebugContext(ctx, "gorm sql", "elapsed", elapsed, "rows", rows, "sql", sql)
	}
}
