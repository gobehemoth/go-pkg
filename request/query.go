package request

import (
	"fmt"
	"net/url"
	"reflect"
	"strconv"
	"time"
)

// encodeQuery 把常见的查询参数形态编码成 url.Values。
//
// 支持：
//   - nil
//   - url.Values / map[string]string / map[string]any / map[string][]string
//   - 结构体或结构体指针，字段按 `url` 标签取值（无标签时用字段名），
//     支持 omitempty 与 "-"，匿名结构体字段会被展开
func encodeQuery(v any) (url.Values, error) {
	values := url.Values{}
	if v == nil {
		return values, nil
	}

	switch q := v.(type) {
	case url.Values:
		return q, nil
	case map[string]string:
		for k, val := range q {
			values.Set(k, val)
		}
		return values, nil
	case map[string][]string:
		for k, vals := range q {
			for _, val := range vals {
				values.Add(k, val)
			}
		}
		return values, nil
	case map[string]any:
		for k, val := range q {
			if err := appendQueryValue(values, k, reflect.ValueOf(val)); err != nil {
				return nil, err
			}
		}
		return values, nil
	}

	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return values, nil
		}
		rv = rv.Elem()
	}

	if rv.Kind() != reflect.Struct {
		return nil, fmt.Errorf("request: 不支持的 query 类型 %T", v)
	}

	if err := encodeStructQuery(values, rv); err != nil {
		return nil, err
	}

	return values, nil
}

// encodeStructQuery 按 `url` 标签把结构体字段写入 url.Values。
func encodeStructQuery(values url.Values, rv reflect.Value) error {
	rt := rv.Type()

	for i := 0; i < rt.NumField(); i++ {
		field := rt.Field(i)
		if field.PkgPath != "" && !field.Anonymous {
			continue // 未导出字段
		}

		tag := field.Tag.Get("url")
		if tag == "-" {
			continue
		}

		name, opts := parseQueryTag(tag, field.Name)
		if name == "" {
			continue
		}

		fv := rv.Field(i)

		// 匿名结构体：展开后合并
		if field.Anonymous && tag == "" {
			ev := fv
			for ev.Kind() == reflect.Pointer {
				if ev.IsNil() {
					break
				}
				ev = ev.Elem()
			}
			if ev.Kind() == reflect.Struct {
				if err := encodeStructQuery(values, ev); err != nil {
					return err
				}
				continue
			}
		}

		if opts.omitempty && isEmptyQueryValue(fv) {
			continue
		}

		if err := appendQueryValue(values, name, fv); err != nil {
			return err
		}
	}

	return nil
}

// queryTagOptions 是 `url` 标签的解析结果。
type queryTagOptions struct {
	omitempty bool
}

// parseQueryTag 解析 `url:"name,omitempty"` 形式的标签。
func parseQueryTag(tag, fieldName string) (string, queryTagOptions) {
	var opts queryTagOptions
	if tag == "" {
		return fieldName, opts
	}

	name := tag
	for i := 0; i < len(tag); i++ {
		if tag[i] == ',' {
			name = tag[:i]
			for _, opt := range splitComma(tag[i+1:]) {
				if opt == "omitempty" {
					opts.omitempty = true
				}
			}
			break
		}
	}

	if name == "" {
		name = fieldName
	}

	return name, opts
}

// splitComma 按逗号切分标签选项。
func splitComma(s string) []string {
	var (
		parts []string
		start int
	)

	for i := 0; i < len(s); i++ {
		if s[i] == ',' {
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	parts = append(parts, s[start:])

	return parts
}

// isEmptyQueryValue 判断字段是否为空（用于 omitempty）。
func isEmptyQueryValue(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Array, reflect.Map, reflect.Slice, reflect.String:
		return v.Len() == 0
	case reflect.Bool:
		return !v.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return v.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return v.Float() == 0
	case reflect.Interface, reflect.Pointer:
		return v.IsNil()
	default:
		return false
	}
}

// appendQueryValue 把单个值写入 url.Values，切片会重复同一个 key。
func appendQueryValue(values url.Values, key string, v reflect.Value) error {
	if !v.IsValid() {
		return nil
	}

	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return nil
		}
		return appendQueryValue(values, key, v.Elem())

	case reflect.Slice, reflect.Array:
		// []byte 按整体字符串处理
		if v.Type().Elem().Kind() == reflect.Uint8 {
			values.Add(key, string(v.Bytes()))
			return nil
		}
		for i := 0; i < v.Len(); i++ {
			if err := appendQueryValue(values, key, v.Index(i)); err != nil {
				return err
			}
		}
		return nil
	}

	s, err := queryValueString(v)
	if err != nil {
		return err
	}
	values.Add(key, s)

	return nil
}

// queryValueString 把基础类型转成查询串文本。
func queryValueString(v reflect.Value) (string, error) {
	if v.CanInterface() {
		switch val := v.Interface().(type) {
		case time.Time:
			return val.Format(time.RFC3339), nil
		case fmt.Stringer:
			return val.String(), nil
		}
	}

	switch v.Kind() {
	case reflect.String:
		return v.String(), nil
	case reflect.Bool:
		return strconv.FormatBool(v.Bool()), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(v.Uint(), 10), nil
	case reflect.Float32:
		return strconv.FormatFloat(v.Float(), 'f', -1, 32), nil
	case reflect.Float64:
		return strconv.FormatFloat(v.Float(), 'f', -1, 64), nil
	default:
		return "", fmt.Errorf("request: 不支持的 query 字段类型 %s", v.Type())
	}
}
