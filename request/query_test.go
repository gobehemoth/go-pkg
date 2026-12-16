package request

import (
	"net/url"
	"testing"
	"time"
)

type queryFilter struct {
	Keyword string   `url:"keyword"`
	Page    int      `url:"page"`
	Size    int      `url:"size,omitempty"`
	Tags    []string `url:"tag"`
	Skip    string   `url:"-"`
	Hidden  string   `url:"hidden,omitempty"`
}

type embeddedFilter struct {
	queryFilter
	Extra string `url:"extra"`
}

func TestEncodeQueryStruct(t *testing.T) {
	values, err := encodeQuery(queryFilter{
		Keyword: "go",
		Page:    2,
		Tags:    []string{"a", "b"},
		Skip:    "x",
	})
	if err != nil {
		t.Fatalf("编码失败: %v", err)
	}

	if values.Get("keyword") != "go" || values.Get("page") != "2" {
		t.Errorf("基础字段不符: %v", values)
	}
	if _, ok := values["size"]; ok {
		t.Errorf("omitempty 未生效: %v", values)
	}
	if _, ok := values["hidden"]; ok {
		t.Errorf("空值 omitempty 未生效: %v", values)
	}
	if len(values["tag"]) != 2 {
		t.Errorf("切片字段不符: %v", values)
	}
	if _, ok := values["Skip"]; ok {
		t.Errorf(`url:"-" 字段不应出现: %v`, values)
	}
}

func TestEncodeQueryPointerAndNil(t *testing.T) {
	values, err := encodeQuery(&queryFilter{Keyword: "go"})
	if err != nil {
		t.Fatalf("指针编码失败: %v", err)
	}
	if values.Get("keyword") != "go" {
		t.Errorf("指针编码不符: %v", values)
	}

	var nilPtr *queryFilter
	values, err = encodeQuery(nilPtr)
	if err != nil || len(values) != 0 {
		t.Errorf("nil 指针应得到空参数: %v %v", values, err)
	}

	values, err = encodeQuery(nil)
	if err != nil || len(values) != 0 {
		t.Errorf("nil 应得到空参数: %v %v", values, err)
	}
}

func TestEncodeQueryEmbedded(t *testing.T) {
	values, err := encodeQuery(embeddedFilter{
		queryFilter: queryFilter{Keyword: "go", Page: 1},
		Extra:       "e",
	})
	if err != nil {
		t.Fatalf("编码失败: %v", err)
	}

	if values.Get("keyword") != "go" || values.Get("extra") != "e" {
		t.Errorf("匿名结构体展开不符: %v", values)
	}
}

func TestEncodeQueryMaps(t *testing.T) {
	cases := []struct {
		name  string
		input any
		want  url.Values
	}{
		{"map[string]string", map[string]string{"a": "1"}, url.Values{"a": {"1"}}},
		{"map[string][]string", map[string][]string{"a": {"1", "2"}}, url.Values{"a": {"1", "2"}}},
		{"map[string]any", map[string]any{"a": 1, "b": true}, url.Values{"a": {"1"}, "b": {"true"}}},
		{"url.Values", url.Values{"a": {"1"}}, url.Values{"a": {"1"}}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := encodeQuery(c.input)
			if err != nil {
				t.Fatalf("编码失败: %v", err)
			}
			if got.Encode() != c.want.Encode() {
				t.Errorf("got=%v want=%v", got, c.want)
			}
		})
	}
}

func TestEncodeQueryValueKinds(t *testing.T) {
	type payload struct {
		Str   string    `url:"str"`
		Bool  bool      `url:"bool"`
		Int   int64     `url:"int"`
		Uint  uint32    `url:"uint"`
		Float float64   `url:"float"`
		Time  time.Time `url:"time"`
		Bytes []byte    `url:"bytes"`
	}

	now := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	values, err := encodeQuery(payload{
		Str:   "s",
		Bool:  true,
		Int:   -3,
		Uint:  7,
		Float: 1.5,
		Time:  now,
		Bytes: []byte("hi"),
	})
	if err != nil {
		t.Fatalf("编码失败: %v", err)
	}

	if values.Get("str") != "s" || values.Get("bool") != "true" ||
		values.Get("int") != "-3" || values.Get("uint") != "7" ||
		values.Get("float") != "1.5" || values.Get("bytes") != "hi" {
		t.Errorf("基础类型编码不符: %v", values)
	}
	if values.Get("time") != now.Format(time.RFC3339) {
		t.Errorf("time 编码不符: %q", values.Get("time"))
	}
}

func TestEncodeQueryUnsupported(t *testing.T) {
	if _, err := encodeQuery(123); err == nil {
		t.Error("非结构体 / 非 map 类型应返回 error")
	}

	type bad struct {
		Ch chan int `url:"ch"`
	}
	if _, err := encodeQuery(bad{Ch: make(chan int)}); err == nil {
		t.Error("不支持的字段类型应返回 error")
	}
}

func TestEncodeQueryUnexportedField(t *testing.T) {
	type withUnexported struct {
		Public  string `url:"public"`
		private string
	}

	values, err := encodeQuery(withUnexported{Public: "p", private: "x"})
	if err != nil {
		t.Fatalf("编码失败: %v", err)
	}
	if values.Get("public") != "p" {
		t.Errorf("导出字段缺失: %v", values)
	}
	if len(values) != 1 {
		t.Errorf("未导出字段不应出现: %v", values)
	}
}
