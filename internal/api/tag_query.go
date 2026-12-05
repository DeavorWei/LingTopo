package api

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"
	"lingtopo/internal/model"
)

// parseTagQuery accepts lossless JSON arrays, repeated parameters and legacy CSV.
// Explicit tags take precedence over the legacy tag parameter, including [].
func parseTagQuery(c *gin.Context) ([]string, error) {
	query := c.Request.URL.Query()
	var raw []string
	var exact bool
	var allowJSON bool
	if values, ok := query["tags"]; ok {
		raw = values
		exact = len(values) > 1
		allowJSON = !exact
	} else if values, ok := query["tags[]"]; ok {
		raw = values
		exact = true
	} else {
		raw = query["tag"]
		exact = len(raw) > 1
	}
	tags := make([]string, 0)
	seen := make(map[string]bool)
	for _, value := range raw {
		var values []string
		if allowJSON && strings.HasPrefix(strings.TrimSpace(value), "[") {
			var decoded []any
			if err := json.Unmarshal([]byte(value), &decoded); err != nil {
				return nil, fmt.Errorf("标签筛选必须是字符串数组: %w", err)
			}
			for _, item := range decoded {
				tag, ok := item.(string)
				if !ok {
					return nil, fmt.Errorf("标签筛选必须是字符串数组")
				}
				values = append(values, tag)
			}
		} else if exact {
			values = []string{value}
		} else {
			values = strings.Split(value, ",")
		}
		for _, tag := range values {
			tag = strings.TrimSpace(tag)
			key := model.DeviceTagKey(tag)
			if tag != "" && !seen[key] {
				tags = append(tags, tag)
				seen[key] = true
			}
		}
	}
	return tags, nil
}
