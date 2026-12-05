package api

import (
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestParseTagQuery(t *testing.T) {
	tests := []struct {
		name      string
		query     url.Values
		want      []string
		wantError bool
	}{
		{name: "absent", query: url.Values{}, want: []string{}},
		{name: "legacy csv", query: url.Values{"tag": {" LAN, vlan10 ,lan "}}, want: []string{"LAN", "vlan10"}},
		{name: "lossless json", query: url.Values{"tags": {`["研发,办公","厂区/一网","LAN","lan"]`}}, want: []string{"研发,办公", "厂区/一网", "LAN"}},
		{name: "explicit empty wins", query: url.Values{"tags": {"[]"}, "tag": {"LAN"}}, want: []string{}},
		{name: "repeated", query: url.Values{"tags": {"甲,乙", "LAN"}}, want: []string{"甲,乙", "LAN"}},
		{name: "bracket parameters", query: url.Values{"tags[]": {"甲,乙"}}, want: []string{"甲,乙"}},
		{name: "repeated bracket label", query: url.Values{"tags": {"[LAN]", "CORE"}}, want: []string{"[LAN]", "CORE"}},
		{name: "bracketed bracket label", query: url.Values{"tags[]": {"[LAN]"}}, want: []string{"[LAN]"}},
		{name: "legacy bracket label", query: url.Values{"tag": {"[LAN]"}}, want: []string{"[LAN]"}},
		{name: "malformed json", query: url.Values{"tags": {`["LAN"`}}, wantError: true},
		{name: "invalid number", query: url.Values{"tags": {`[12]`}}, wantError: true},
		{name: "invalid null entry", query: url.Values{"tags": {`[null]`}}, wantError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("GET", "/?"+tt.query.Encode(), nil)
			got, err := parseTagQuery(c)
			if (err != nil) != tt.wantError {
				t.Fatalf("parse error = %v, expectedError=%v", err, tt.wantError)
			}
			if err == nil && !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}
