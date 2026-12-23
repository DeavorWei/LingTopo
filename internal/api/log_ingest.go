package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"lingtopo/internal/model"
)

// FrontendLogWriter acknowledges records only after the logger reports success.
// RotateLogger implements this interface; HTTP callers must observe its errors.
type FrontendLogWriter interface {
	WriteFrontendErr(level, module, message, clientTime string) error
}

// decodeFrontendLogs validates the complete supported payload before any write,
// so a malformed later array item cannot produce a partially accepted request.
func decodeFrontendLogs(raw []byte) ([]model.FrontendLogItem, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("日志请求体不能为空")
	}
	var items []model.FrontendLogItem
	switch trimmed[0] {
	case '[':
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return nil, fmt.Errorf("日志数组解析失败: %w", err)
		}
	case '{':
		var object map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &object); err != nil {
			return nil, fmt.Errorf("日志对象解析失败: %w", err)
		}
		if logs, present := object["logs"]; present {
			logs = bytes.TrimSpace(logs)
			if len(logs) == 0 || logs[0] != '[' {
				return nil, fmt.Errorf("logs 必须是日志数组")
			}
			if err := json.Unmarshal(logs, &items); err != nil {
				return nil, fmt.Errorf("logs 数组解析失败: %w", err)
			}
		} else {
			var item model.FrontendLogItem
			if err := json.Unmarshal(trimmed, &item); err != nil {
				return nil, fmt.Errorf("日志对象解析失败: %w", err)
			}
			items = []model.FrontendLogItem{item}
		}
	default:
		return nil, fmt.Errorf("日志请求必须是日志对象或数组")
	}
	if len(items) > 100 {
		return nil, fmt.Errorf("单次日志批量最多允许 100 条，实际收到 %d 条", len(items))
	}
	for i, item := range items {
		if strings.TrimSpace(item.Message) == "" {
			return nil, fmt.Errorf("日志第 %d 条 message 不能为空", i+1)
		}
	}
	return items, nil
}
