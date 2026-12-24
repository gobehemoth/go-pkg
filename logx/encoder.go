package logx

import (
	"bytes"
	"encoding/json"

	"go.uber.org/zap/buffer"
	"go.uber.org/zap/zapcore"
)

// bufPool 是 head 部分的缓冲区池。
var bufPool = buffer.NewPool()

// orderedJSONEncoder 让 time 成为 JSON 日志的第一个字段。
//
// zap 的 JSON 编码器输出顺序是固定的：level -> time -> logger -> caller -> content -> 字段，
// 无法通过 EncoderConfig 调整。这里把 time / level / content 三个键提到最前面，
// 其余字段（logger / caller / 业务字段 / stack）顺序保持不变：
//
//	{"time":"2026-12-23 20:12:13.123","level":"info","content":"...","caller":"a.go:1",...}
type orderedJSONEncoder struct {
	// 内嵌底层 JSON 编码器，承接 ObjectEncoder 的全部 Add* 方法。
	zapcore.Encoder

	layout string
}

// newOrderedJSONEncoder 构造「time 优先」的 JSON 编码器。
//
// ec 中的 TimeKey / LevelKey / MessageKey 交由 head 输出，
// 底层 body 编码器只负责 logger / caller / 业务字段 / stack。
func newOrderedJSONEncoder(ec zapcore.EncoderConfig, layout string) zapcore.Encoder {
	bodyCfg := ec
	bodyCfg.TimeKey = ""
	bodyCfg.LevelKey = ""
	bodyCfg.MessageKey = ""

	return &orderedJSONEncoder{
		Encoder: zapcore.NewJSONEncoder(bodyCfg),
		layout:  layout,
	}
}

// Clone 复制编码器（zap 每次写日志都会 Clone）。
func (e *orderedJSONEncoder) Clone() zapcore.Encoder {
	return &orderedJSONEncoder{
		Encoder: e.Encoder.Clone(),
		layout:  e.layout,
	}
}

// EncodeEntry 先写 time / level / content，再拼接底层编码的其余字段。
func (e *orderedJSONEncoder) EncodeEntry(ent zapcore.Entry, fields []zapcore.Field) (*buffer.Buffer, error) {
	body, err := e.Encoder.EncodeEntry(ent, fields)
	if err != nil {
		return nil, err
	}

	head := e.encodeHead(ent)
	merged := mergeJSONObject(head, body)
	body.Free()

	return merged, nil
}

// encodeHead 生成 {"time":..,"level":..,"content":..}（不含结尾的 }）。
func (e *orderedJSONEncoder) encodeHead(ent zapcore.Entry) *buffer.Buffer {
	head := bufPool.Get()

	head.AppendString(`{"`)
	head.AppendString(TimeKey)
	head.AppendString(`":`)
	appendJSONString(head, ent.Time.Local().Format(e.layout))

	head.AppendString(`,"`)
	head.AppendString(LevelKey)
	head.AppendString(`":`)
	appendJSONString(head, ent.Level.String())

	head.AppendString(`,"`)
	head.AppendString(MessageKey)
	head.AppendString(`":`)
	appendJSONString(head, ent.Message)

	return head
}

// appendJSONString 把字符串按 JSON 字符串（含引号）写入缓冲区。
func appendJSONString(buf *buffer.Buffer, s string) {
	b, err := json.Marshal(s)
	if err != nil { // string 不会失败，兜底按原样输出
		buf.AppendByte('"')
		buf.AppendString(s)
		buf.AppendByte('"')

		return
	}

	buf.Write(b)
}

// mergeJSONObject 把 body 的字段并入 head，返回 head（body 由调用方释放）。
func mergeJSONObject(head, body *buffer.Buffer) *buffer.Buffer {
	// body 形如 {"k":v,...}\n，空对象则只有 {}
	bb := bytes.TrimRight(body.Bytes(), "\n")

	if len(bb) > 2 {
		head.AppendByte(',')
		head.Write(bb[1:]) // 去掉开头的 '{'，保留结尾的 '}'
	} else {
		head.AppendByte('}')
	}

	head.AppendString(zapcore.DefaultLineEnding)

	return head
}
