package claudepool

import (
	"net/http"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var requestIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// ValidateLogQuery checks the gateway query and fills the default page size.
func ValidateLogQuery(query *LogQuery) error {
	if query == nil || strings.TrimSpace(query.RequestID) == "" && strings.TrimSpace(query.UpstreamRequestID) == "" && strings.TrimSpace(query.SessionID) == "" {
		return Failure("INVALID_PARAMS", "请至少填写一种请求或会话编号。", http.StatusBadRequest)
	}
	if query.RequestID != "" && !requestIDPattern.MatchString(query.RequestID) {
		return Failure("INVALID_PARAMS", "请求 ID 应为完整的 UUID。", http.StatusBadRequest)
	}
	if !validIdentifier(query.SessionID, 256) || !validIdentifier(query.UpstreamRequestID, 512) || !validIdentifier(query.Cursor, 2048) ||
		query.PageSize < 0 || query.PageSize > 50 || query.From < 0 || query.To < 0 || query.From != 0 && query.To != 0 && query.From >= query.To {
		return Failure("INVALID_PARAMS", "查询参数超出范围，请检查编号、时间和分页设置。", http.StatusBadRequest)
	}
	if query.PageSize == 0 {
		query.PageSize = 20
	}
	return nil
}

func ValidateBanSession(session string) error {
	if strings.TrimSpace(session) == "" || !validIdentifier(session, 256) {
		return Failure("INVALID_PARAMS", "请填写不超过 256 字节的 Session ID。", http.StatusBadRequest)
	}
	return nil
}

func validIdentifier(value string, maximum int) bool {
	return len(value) <= maximum && utf8.ValidString(value) && strings.IndexFunc(value, unicode.IsControl) == -1
}
