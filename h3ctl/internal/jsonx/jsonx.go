package jsonx

// 轻量 JSON 取值辅助 —— stdlib encoding/json 足够, 不引第三方。

import (
	"bytes"
	"encoding/json"
)

func Marshal(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// String: 取顶层(或 "a.b" 两级)字符串字段, 缺失返回 ""
func String(body, path string) string {
	v := Path(body, path)
	s, _ := v.(string)
	return s
}

func Number(body, path string) float64 {
	v := Path(body, path)
	n, _ := v.(float64)
	return n
}

func Path(body, path string) any {
	var m map[string]any
	if json.Unmarshal([]byte(body), &m) != nil {
		return nil
	}
	cur := any(m)
	for _, part := range bytes.Split([]byte(path), []byte(".")) {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur, ok = mm[string(part)]
		if !ok {
			return nil
		}
	}
	return cur
}

// Objects: 取某字段下的对象数组
func Objects(body, field string) []map[string]any {
	var m map[string]any
	if json.Unmarshal([]byte(body), &m) != nil {
		return nil
	}
	arr, ok := m[field].([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(arr))
	for _, it := range arr {
		if om, ok := it.(map[string]any); ok {
			out = append(out, om)
		}
	}
	return out
}

func Fstr(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}
