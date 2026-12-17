package gormx

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// record 捕获一条 slog 记录。
type record struct {
	level slog.Level
	msg   string
	attrs map[string]any
}

// captureHandler 把 slog 记录收集到切片，用于断言。
type captureHandler struct {
	records *[]record
}

func (h captureHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h captureHandler) Handle(_ context.Context, r slog.Record) error {
	rec := record{level: r.Level, msg: r.Message, attrs: map[string]any{}}
	r.Attrs(func(a slog.Attr) bool {
		rec.attrs[a.Key] = a.Value.Any()
		return true
	})
	*h.records = append(*h.records, rec)
	return nil
}
func (h captureHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h captureHandler) WithGroup(string) slog.Handler      { return h }

func newCapture() (*slog.Logger, *[]record) {
	var recs []record
	return slog.New(captureHandler{records: &recs}), &recs
}

func TestTraceSQLError(t *testing.T) {
	log, recs := newCapture()
	l := New(log, Options{})
	l.Trace(context.Background(), time.Now(), func() (string, int64) {
		return "SELECT 1", 0
	}, errors.New("connection refused"))

	if len(*recs) != 1 {
		t.Fatalf("期望 1 条记录，得到 %d", len(*recs))
	}
	r := (*recs)[0]
	if r.level != slog.LevelError || r.msg != "gorm sql error" {
		t.Fatalf("期望 error 级 gorm sql error，得到 %v %q", r.level, r.msg)
	}
	if r.attrs["sql"] != "SELECT 1" {
		t.Fatalf("缺少 sql 属性：%v", r.attrs)
	}
}

func TestTraceRecordNotFoundIgnored(t *testing.T) {
	log, recs := newCapture()
	l := New(log, Options{IgnoreRecordNotFoundError: true})
	l.Trace(context.Background(), time.Now(), func() (string, int64) {
		return "SELECT 1", 0
	}, gorm.ErrRecordNotFound)
	if len(*recs) != 0 {
		t.Fatalf("ErrRecordNotFound 应被忽略，得到 %d 条记录", len(*recs))
	}
}

func TestTraceSlowSQL(t *testing.T) {
	log, recs := newCapture()
	l := New(log, Options{SlowThreshold: time.Millisecond})
	l.Trace(context.Background(), time.Now().Add(-time.Second), func() (string, int64) {
		return "SELECT pg_sleep(1)", 1
	}, nil)

	if len(*recs) != 1 {
		t.Fatalf("期望 1 条记录，得到 %d", len(*recs))
	}
	if r := (*recs)[0]; r.level != slog.LevelWarn || r.msg != "gorm slow sql" {
		t.Fatalf("期望 warn 级 gorm slow sql，得到 %v %q", r.level, r.msg)
	}
}

func TestTraceNormalSQLAtDebug(t *testing.T) {
	log, recs := newCapture()
	l := New(log, Options{})
	l.Trace(context.Background(), time.Now(), func() (string, int64) {
		return "SELECT 1", 1
	}, nil)

	if len(*recs) != 1 {
		t.Fatalf("期望 1 条记录，得到 %d", len(*recs))
	}
	if r := (*recs)[0]; r.level != slog.LevelDebug || r.msg != "gorm sql" {
		t.Fatalf("期望 debug 级 gorm sql，得到 %v %q", r.level, r.msg)
	}
}

func TestSilentSuppressesAll(t *testing.T) {
	log, recs := newCapture()
	l := New(log, Options{}).LogMode(logger.Silent)
	l.Trace(context.Background(), time.Now(), func() (string, int64) { return "SELECT 1", 1 }, errors.New("x"))
	l.Info(context.Background(), "hello %s", "world")
	l.Warn(context.Background(), "w")
	l.Error(context.Background(), "e")
	if len(*recs) != 0 {
		t.Fatalf("Silent 级别应无输出，得到 %d 条记录", len(*recs))
	}
}

func TestLogModeReturnsCopy(t *testing.T) {
	log, recs := newCapture()
	l := New(log, Options{})
	muted := l.LogMode(logger.Silent)
	muted.Error(context.Background(), "不应输出")
	if len(*recs) != 0 {
		t.Fatalf("LogMode 副本应静默，得到 %d 条记录", len(*recs))
	}
	// 原实例不受影响
	l.Error(context.Background(), "应输出")
	if len(*recs) != 1 {
		t.Fatalf("原实例应仍输出，得到 %d 条记录", len(*recs))
	}
}

func TestInfoFormatsArgs(t *testing.T) {
	log, recs := newCapture()
	l := New(log, Options{})
	l.Info(context.Background(), "rows=%d table=%s", 3, "p_kbs")
	if len(*recs) != 1 || (*recs)[0].msg != "rows=3 table=p_kbs" {
		t.Fatalf("格式化错误：%v", *recs)
	}
}
