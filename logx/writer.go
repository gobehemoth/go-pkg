package logx

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap/zapcore"
	"gopkg.in/natefinch/lumberjack.v2"
)

// buildWriteSyncer 按配置构造输出目标。
//
//	output = stdout / stderr  -> 标准输出 / 标准错误
//	output = 文件路径          -> 按 rotation 切割，keep_days 控制保留天数
//	console = true            -> 落盘的同时也写到标准输出
func buildWriteSyncer(cfg Config) (zapcore.WriteSyncer, func() error, error) {
	var syncers []zapcore.WriteSyncer
	closer := func() error { return nil }

	switch strings.ToLower(cfg.Output) {
	case OutputStdout:
		syncers = append(syncers, zapcore.Lock(os.Stdout))
	case OutputStderr:
		syncers = append(syncers, zapcore.Lock(os.Stderr))
	default:
		w, err := newFileWriter(cfg)
		if err != nil {
			return nil, nil, err
		}

		syncers = append(syncers, zapcore.AddSync(w))
		closer = w.Close

		if cfg.Console {
			syncers = append(syncers, zapcore.Lock(os.Stdout))
		}
	}

	if len(syncers) == 1 {
		return syncers[0], closer, nil
	}

	return zapcore.NewMultiWriteSyncer(syncers...), closer, nil
}

// fileWriter 是支持按天 / 按大小切割的日志文件写入器。
type fileWriter struct {
	mu sync.Mutex

	path      string
	rotation  string
	keepDays  int
	maxSize   int
	maxBackup int
	compress  bool
	localTime bool

	// size 切割直接委托给 lumberjack
	size *lumberjack.Logger

	// daily 切割自行管理文件句柄
	file    *os.File
	curDate string
	now     func() time.Time
}

// newFileWriter 构造文件写入器。
func newFileWriter(cfg Config) (*fileWriter, error) {
	path := filepath.Clean(cfg.Output)
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("logx: create log dir %q: %w", dir, err)
		}
	}

	w := &fileWriter{
		path:      path,
		rotation:  strings.ToLower(cfg.Rotation),
		keepDays:  cfg.KeepDays,
		maxSize:   cfg.MaxSize,
		maxBackup: cfg.MaxBackups,
		compress:  cfg.Compress,
		localTime: cfg.LocalTime,
		now:       time.Now,
	}

	if w.rotation == RotationDaily {
		// 按天切割的文件在首次写入时创建，避免初始化即产生空文件
		return w, nil
	}

	w.size = &lumberjack.Logger{
		Filename:   path,
		MaxSize:    cfg.MaxSize,
		MaxBackups: cfg.MaxBackups,
		MaxAge:     cfg.KeepDays,
		Compress:   cfg.Compress,
		LocalTime:  cfg.LocalTime,
	}

	return w, nil
}

// Write 写入日志内容。
func (w *fileWriter) Write(p []byte) (int, error) {
	if w.size != nil {
		return w.size.Write(p)
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	date := w.dateString()
	if w.file == nil || date != w.curDate {
		if err := w.rotateDailyLocked(); err != nil {
			return 0, err
		}
	}

	return w.file.Write(p)
}

// Sync 刷新文件缓冲。
func (w *fileWriter) Sync() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.file != nil {
		return w.file.Sync()
	}

	return nil
}

// Close 关闭文件句柄。
func (w *fileWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.size != nil {
		return w.size.Close()
	}

	if w.file != nil {
		err := w.file.Close()
		w.file = nil

		return err
	}

	return nil
}

// dateString 返回当前日期字符串。
func (w *fileWriter) dateString() string {
	now := w.now()
	if !w.localTime {
		now = now.UTC()
	}

	return now.Format("2006-01-02")
}

// rotateDaily 切换到当天文件并清理过期文件（调用方需自行加锁）。
func (w *fileWriter) rotateDaily() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	return w.rotateDailyLocked()
}

func (w *fileWriter) rotateDailyLocked() error {
	date := w.dateString()
	if w.file != nil && date == w.curDate {
		return nil
	}

	if w.file != nil {
		_ = w.file.Close()
		w.file = nil
	}

	name := w.dailyName(date)
	f, err := os.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("logx: open log file %q: %w", name, err)
	}

	w.file = f
	w.curDate = date

	w.cleanExpired()

	return nil
}

// dailyName 生成按天切割的文件名：app.log -> app-2026-12-16.log
func (w *fileWriter) dailyName(date string) string {
	ext := filepath.Ext(w.path)
	base := strings.TrimSuffix(w.path, ext)

	return base + "-" + date + ext
}

// cleanExpired 清理超过 keep_days 的历史文件。
func (w *fileWriter) cleanExpired() {
	if w.keepDays <= 0 {
		return
	}

	dir := filepath.Dir(w.path)
	ext := filepath.Ext(w.path)
	prefix := strings.TrimSuffix(filepath.Base(w.path), ext) + "-"

	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	deadline := w.now().AddDate(0, 0, -w.keepDays)

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		name := entry.Name()
		if !strings.HasPrefix(name, prefix) {
			continue
		}

		datePart := strings.TrimSuffix(strings.TrimPrefix(name, prefix), ext)
		datePart = strings.TrimSuffix(datePart, ".gz")
		if len(datePart) != len("2006-01-02") {
			continue
		}

		day, err := time.ParseInLocation("2006-01-02", datePart, time.Local)
		if err != nil {
			continue
		}

		if day.Before(deadline) {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

// listLogFiles 返回目录下按名称排序的日志文件名，便于测试与排查。
func (w *fileWriter) listLogFiles() ([]string, error) {
	entries, err := os.ReadDir(filepath.Dir(w.path))
	if err != nil {
		return nil, err
	}

	var names []string
	for _, entry := range entries {
		if !entry.IsDir() {
			names = append(names, entry.Name())
		}
	}

	sort.Strings(names)

	return names, nil
}
