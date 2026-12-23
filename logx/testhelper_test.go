package logx

import (
	"bytes"
	"sync"

	"go.uber.org/zap/zapcore"
)

// syncBuffer 是并发安全的内存缓冲，用于测试日志输出。
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

func (b *syncBuffer) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.buf.Reset()
}

// zapcoreAddSync 把缓冲包装成 zap 的 WriteSyncer。
func zapcoreAddSync(b *syncBuffer) zapcore.WriteSyncer {
	return zapcore.AddSync(b)
}
