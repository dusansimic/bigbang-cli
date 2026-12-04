package service

import (
	"strconv"
	"strings"
)

func quote(s string) string { return strconv.Quote(s) }

func joinQuoted(items []string, limit int) string {
	if len(items) > limit {
		items = append(items[:limit:limit], "...")
	}
	return strings.Join(items, ", ")
}
