package adapter

import (
	"strings"
	"time"
)

const maxAdapterPages = 200

func pageTotal(total, pageSize int) int {
	if pageSize <= 0 || total <= 0 {
		return 1
	}
	pages := (total + pageSize - 1) / pageSize
	if pages > maxAdapterPages {
		return maxAdapterPages
	}
	return pages
}

func dateFromMillis(value int64, loc *time.Location) string {
	if value <= 0 {
		return ""
	}
	if loc == nil {
		loc = time.Local
	}
	return time.UnixMilli(value).In(loc).Format("2006-01-02")
}

func dateFromText(value string, loc *time.Location) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if loc == nil {
		loc = time.Local
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.In(loc).Format("2006-01-02")
		}
	}
	if len(value) >= 10 {
		return value[:10]
	}
	return value
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func joinFirst(values []string, limit int, separator string) string {
	values = uniqueStrings(values)
	if limit > 0 && len(values) > limit {
		values = values[:limit]
	}
	return strings.Join(values, separator)
}

func splitLocationText(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool {
		switch r {
		case '，', ',', '/', '|', '、', ';', '；':
			return true
		default:
			return r == ' ' || r == '\t' || r == '\n'
		}
	})
}
