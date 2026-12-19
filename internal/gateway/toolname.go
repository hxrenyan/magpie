package gateway

import (
	"unicode/utf8"

	"github.com/yetone/magpie/internal/lazyre"
)

// unsafeToolChars 是 MCP 客户端不接受的工具名字符，换成连字符。
var unsafeToolChars = lazyre.New(`[^A-Za-z0-9_-]+`)

// cutName 把 s 截到最多 n 个字节，并且落在字符边界上。
func cutName(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
