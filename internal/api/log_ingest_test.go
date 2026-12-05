package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"lingtopo/internal/config"
	"lingtopo/internal/logger"
)

type recordingFrontendLogWriter struct {
	failAt    int
	calls     int
	succeeded []string
}

func (w *recordingFrontendLogWriter) WriteFrontendErr(level, module, message, clientTime string) error {
	w.calls++
	if w.failAt == w.calls {
		return errors.New("injected log write failure")
	}
	w.succeeded = append(w.succeeded, message)
	return nil
}

type logIngestResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Written int `json:"written"`
	} `json:"data"`
}

func performLogIngest(t *testing.T, writer FrontendLogWriter, body string) (int, logIngestResponse) {
	t.Helper()
	router := NewRouter(&ServerDeps{Config: &config.AppConfig{Host: "127.0.0.1", Port: 18080}, RotateLog: writer})
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18080/api/v1/logs", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	var response logIngestResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v body=%s", err, recorder.Body.String())
	}
	return recorder.Code, response
}

func TestLogIngestRejectsInvalidPayloadBeforeAnyWrite(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		want       int
	}{
		{name: "truncated array", body: "[{\"message\":\"first\"},", want: 400},
		{name: "malformed object", body: "{\"logs\":[", want: 400},
		{name: "invalid later item", body: "[{\"message\":\"first\"},{\"message\":42}]", want: 400},
		{name: "trailing JSON", body: "{\"message\":\"first\"} {\"message\":\"second\"}", want: 400},
		{name: "scalar", body: "42", want: 400},
		{name: "null", body: "null", want: 400},
		{name: "empty body", body: " \n\t", want: 400},
		{name: "unknown shape", body: "{\"other\":\"value\"}", want: 400},
		{name: "null logs", body: "{\"logs\":null}", want: 400},
		{name: "object logs", body: "{\"logs\":{\"message\":\"first\"}}", want: 400},
		{name: "blank later message", body: "[{\"message\":\"first\"},{\"message\":\"  \"}]", want: 400},
		{name: "null array item", body: "[null]", want: 400},
	} {
		t.Run(tt.name, func(t *testing.T) {
			writer := &recordingFrontendLogWriter{}
			status, response := performLogIngest(t, writer, tt.body)
			if status != tt.want || response.Code != -1 || writer.calls != 0 {
				t.Fatalf("status=%d code=%d writer calls=%d message=%s", status, response.Code, writer.calls, response.Message)
			}
		})
	}
}

func TestLogIngestAcceptsSupportedPayloadsWithAccurateCount(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		want       int
	}{
		{"single", `{"message":"one"}`, 1},
		{"array", `[{"message":"one"},{"message":"two"}]`, 2},
		{"wrapper", `{"logs":[{"message":"one"},{"message":"two"}]}`, 2},
		{"empty array", `[]`, 0},
		{"empty wrapper", `{"logs":[]}`, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			writer := &recordingFrontendLogWriter{}
			status, response := performLogIngest(t, writer, tt.body)
			if status != 200 || response.Code != 0 || response.Data.Written != tt.want || writer.calls != tt.want {
				t.Fatalf("status=%d response=%+v calls=%d", status, response, writer.calls)
			}
		})
	}
}

func TestLogIngestReportsFailedAndPartialWrites(t *testing.T) {
	const body = `[{"message":"one"},{"message":"two"},{"message":"three"}]`
	for _, failAt := range []int{1, 2} {
		writer := &recordingFrontendLogWriter{failAt: failAt}
		status, response := performLogIngest(t, writer, body)
		if status != 500 || response.Code != -1 || response.Data.Written != failAt-1 || writer.calls != failAt || len(writer.succeeded) != failAt-1 {
			t.Fatalf("failure=%d status=%d response=%+v calls=%d succeeded=%v", failAt, status, response, writer.calls, writer.succeeded)
		}
	}
	status, response := performLogIngest(t, nil, `{"message":"one"}`)
	if status != 500 || response.Data.Written != 0 {
		t.Fatalf("missing sink falsely acknowledged: status=%d response=%+v", status, response)
	}
}

func TestLogIngestRejectsTypedNilLogger(t *testing.T) {
	var sink *logger.RotateLogger
	status, response := performLogIngest(t, sink, `{"message":"must fail"}`)
	if status != 500 || response.Data.Written != 0 {
		t.Fatalf("typed-nil logger falsely acknowledged: status=%d response=%+v", status, response)
	}
}

func TestLogIngestPropagatesClosedLoggerFailure(t *testing.T) {
	sink, err := logger.NewRotateLogger(t.TempDir(), 1024, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := sink.Close(); err != nil {
		t.Fatal(err)
	}
	status, response := performLogIngest(t, sink, `{"message":"must fail"}`)
	if status != 500 || response.Code != -1 || response.Data.Written != 0 {
		t.Fatalf("closed logger falsely acknowledged: status=%d response=%+v", status, response)
	}
}
