package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"seanime/internal/core"
	"seanime/internal/util"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/labstack/echo/v4"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"
)

func TestTruncateClientErrorField(t *testing.T) {
	assert.Equal(t, "short", truncateClientErrorField("  short \n", 10))
	assert.Equal(t, "abcde…", truncateClientErrorField("abcdefgh", 5))

	// Cutting inside a multi-byte character must not produce invalid UTF-8.
	truncated := truncateClientErrorField(strings.Repeat("é", 10), 5)
	assert.True(t, utf8.ValidString(truncated))
	assert.Equal(t, "éé…", truncated)
}

func TestReportClientErrorLine(t *testing.T) {
	assert.Equal(t, "boom  12:00 INF forged", clientErrorLine("boom\r\n12:00 INF forged"))
	assert.Equal(t, "[31mred [0m", clientErrorLine("\x1b[31mred\x1b[0m"))
	assert.Equal(t, "a b", clientErrorLine("a\x7fb"))

	line := clientErrorLine(strings.Repeat("日", 200))
	assert.True(t, utf8.ValidString(line))
	assert.True(t, strings.HasSuffix(line, "…"))
	assert.LessOrEqual(t, len(line), clientErrorMaxFieldLength+len("…"))
}

func newClientErrorTestHandler(t *testing.T, limiter *rate.Limiter) (*Handler, *bytes.Buffer) {
	prev := clientErrorLimiter
	clientErrorLimiter = limiter
	t.Cleanup(func() { clientErrorLimiter = prev })

	buf := &bytes.Buffer{}
	logger := zerolog.New(buf)
	return &Handler{App: &core.App{Logger: &logger}}, buf
}

func reportClientError(h *Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/client-errors", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	req.Header.Set("User-Agent", "agent\nINF forged")
	rec := httptest.NewRecorder()
	_ = h.HandleReportClientError(echo.New().NewContext(req, rec))
	return rec
}

func TestReportClientErrorSanitizesFields(t *testing.T) {
	h, buf := newClientErrorTestHandler(t, rate.NewLimiter(rate.Inf, 1))

	rec := reportClientError(h, `{"source":"player\u001b[2J","message":"line1\nERR forged","url":"/a\r\nb","detail":"stack\nframe"}`)
	require.Equal(t, http.StatusOK, rec.Code)

	out := buf.String()
	assert.NotContains(t, out, `\u001b`)

	var evt map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &evt))
	assert.Equal(t, "client: error", evt["message"])
	assert.Equal(t, "line1 ERR forged", evt["clientMessage"])
	assert.Equal(t, "player [2J", evt["source"])
	assert.Equal(t, "/a  b", evt["url"])
	assert.Equal(t, "agent INF forged", evt["userAgent"])
	assert.Equal(t, "stack\nframe", evt["detail"])

	var consoleOut bytes.Buffer
	cw := zerolog.ConsoleWriter{
		Out:           &consoleOut,
		NoColor:       true,
		FormatMessage: util.ZerologFormatMessageSimple,
	}
	_, err := cw.Write(buf.Bytes())
	require.NoError(t, err)
	assert.Contains(t, consoleOut.String(), "client > error")
	assert.Contains(t, consoleOut.String(), "line1 ERR forged")
}

func TestReportClientErrorRejectsOversizedBody(t *testing.T) {
	h, buf := newClientErrorTestHandler(t, rate.NewLimiter(rate.Inf, 1))

	rec := reportClientError(h, `{"message":"`+strings.Repeat("a", clientErrorMaxBodySize)+`"}`)
	assert.NotEqual(t, http.StatusOK, rec.Code)
	assert.Empty(t, buf.String())
}

func TestReportClientErrorRateLimitsBeforeReadingBody(t *testing.T) {
	h, buf := newClientErrorTestHandler(t, rate.NewLimiter(0, 0))

	// The body is invalid JSON: reading it would answer with an error instead of false
	rec := reportClientError(h, `{not json`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "false")
	assert.Empty(t, buf.String())
}
