package gormx

import (
	"errors"

	"github.com/zeromicro/go-zero/core/trace"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	oteltrace "go.opentelemetry.io/otel/trace"
	"gorm.io/gorm"
)

// spanKey 是把 span 暂存在 gorm 实例上的键名。
const spanKey = "gormx:span"

// traceSpanName 是 SQL span 的名称。
const traceSpanName = "gorm.sql"

// traceBefore 返回「创建 span」的前置回调。
func traceBefore(op string) func(*gorm.DB) {
	return func(db *gorm.DB) {
		if db.Statement == nil || db.Statement.Context == nil {
			return
		}

		tracer := trace.TracerFromContext(db.Statement.Context)
		ctx, span := tracer.Start(db.Statement.Context, traceSpanName,
			oteltrace.WithSpanKind(oteltrace.SpanKindClient),
			oteltrace.WithAttributes(attribute.String("db.operation", op)),
		)

		db.Statement.Context = ctx
		db.InstanceSet(spanKey, span)
	}
}

// traceAfter 结束 span，并记录 SQL 文本与错误状态。
func traceAfter(db *gorm.DB) {
	val, ok := db.InstanceGet(spanKey)
	if !ok {
		return
	}

	span, ok := val.(oteltrace.Span)
	if !ok {
		return
	}

	defer span.End()

	if db.Statement != nil && db.Statement.SQL.Len() > 0 {
		span.SetAttributes(attribute.String("db.statement", db.Statement.SQL.String()))
	}

	if err := db.Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		span.SetStatus(codes.Error, err.Error())
		span.RecordError(err)

		return
	}

	span.SetStatus(codes.Ok, "")
}

// registerTrace 注册链路追踪回调：每条 SQL 创建 OpenTelemetry span。
//
// 与 go-zero sqlx 的 trace 行为对齐：span 名称统一，SQL 文本写入 db.statement 属性，
// 出错时记录错误并把 span 状态置为 Error。
func (d *DB) registerTrace() error {
	cb := d.DB.Callback()

	// gorm 的 processor 类型未导出，这里按操作逐个注册，避免依赖内部类型。
	ops := []struct {
		op       string
		register func(before, after func(*gorm.DB)) error
	}{
		{"create", func(before, after func(*gorm.DB)) error {
			if err := cb.Create().Before("gorm:create").Register("gormx:trace_before_create", before); err != nil {
				return err
			}

			return cb.Create().After("gorm:create").Register("gormx:trace_after_create", after)
		}},
		{"query", func(before, after func(*gorm.DB)) error {
			if err := cb.Query().Before("gorm:query").Register("gormx:trace_before_query", before); err != nil {
				return err
			}

			return cb.Query().After("gorm:query").Register("gormx:trace_after_query", after)
		}},
		{"update", func(before, after func(*gorm.DB)) error {
			if err := cb.Update().Before("gorm:update").Register("gormx:trace_before_update", before); err != nil {
				return err
			}

			return cb.Update().After("gorm:update").Register("gormx:trace_after_update", after)
		}},
		{"delete", func(before, after func(*gorm.DB)) error {
			if err := cb.Delete().Before("gorm:delete").Register("gormx:trace_before_delete", before); err != nil {
				return err
			}

			return cb.Delete().After("gorm:delete").Register("gormx:trace_after_delete", after)
		}},
		{"row", func(before, after func(*gorm.DB)) error {
			if err := cb.Row().Before("gorm:row").Register("gormx:trace_before_row", before); err != nil {
				return err
			}

			return cb.Row().After("gorm:row").Register("gormx:trace_after_row", after)
		}},
		{"raw", func(before, after func(*gorm.DB)) error {
			if err := cb.Raw().Before("gorm:raw").Register("gormx:trace_before_raw", before); err != nil {
				return err
			}

			return cb.Raw().After("gorm:raw").Register("gormx:trace_after_raw", after)
		}},
	}

	for _, o := range ops {
		if err := o.register(traceBefore(o.op), traceAfter); err != nil {
			return err
		}
	}

	return nil
}
