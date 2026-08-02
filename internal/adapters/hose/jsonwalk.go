package hose

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

type FieldAliases struct {
	Ticker []string
	Title  []string
	Date   []string
	URL    []string
}

var defaultAliases = FieldAliases{
	Ticker: []string{"symbol", "stockSymbol", "code", "ticker"},
	Title:  []string{"title", "name", "subject", "headline"},
	Date:   []string{"publishedAt", "publishDate", "date", "createdAt"},
	URL:    []string{"attachmentUrl", "fileUrl", "downloadUrl", "url"},
}

type Record struct {
	Ticker  string
	Title   string
	Date    time.Time
	RawDate string
	URL     string
}

func (a FieldAliases) Record(object map[string]any) (Record, bool) {
	ticker, okTicker := aliasString(object, a.Ticker)
	title, okTitle := aliasString(object, a.Title)
	rawDate, okDate := aliasString(object, a.Date)
	artifact, okURL := aliasString(object, a.URL)
	if !okTicker || !okTitle || !okDate || !okURL {
		return Record{}, false
	}
	date, err := parseHOSEDate(rawDate)
	if err != nil {
		return Record{}, false
	}
	return Record{Ticker: normalizeTicker(ticker), Title: title, Date: date, RawDate: rawDate, URL: artifact}, true
}

func ExtractRecords(body []byte, aliases FieldAliases) ([]Record, error) {
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		return nil, err
	}
	records := make([]Record, 0)
	walkObjects(value, func(object map[string]any) {
		if record, ok := aliases.Record(object); ok {
			records = append(records, record)
		}
	})
	return records, nil
}

func walkObjects(value any, visit func(map[string]any)) {
	switch value := value.(type) {
	case map[string]any:
		visit(value)
		keys := make([]string, 0, len(value))
		for key := range value {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			walkObjects(value[key], visit)
		}
	case []any:
		for _, item := range value {
			walkObjects(item, visit)
		}
	}
}

func aliasString(object map[string]any, aliases []string) (string, bool) {
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, alias := range aliases {
		for _, key := range keys {
			value := object[key]
			if normalizeKey(key) != normalizeKey(alias) {
				continue
			}
			text, ok := scalarString(value)
			if ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text), true
			}
		}
	}
	return "", false
}

func scalarString(value any) (string, bool) {
	switch value := value.(type) {
	case string:
		return value, true
	case json.Number:
		return value.String(), true
	case float64:
		return fmt.Sprintf("%v", value), true
	case bool:
		return fmt.Sprintf("%t", value), true
	default:
		return "", false
	}
}

func normalizeKey(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(value) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
