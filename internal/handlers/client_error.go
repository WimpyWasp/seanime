package handlers

import (
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/labstack/echo/v4"
	"golang.org/x/time/rate"
)

const (
	clientErrorMaxBodySize     = 16 << 10
	clientErrorMaxFieldLength  = 256
	clientErrorMaxDetailLength = 4096
)

// clientErrorLimiter keeps a client stuck in an error loop from flooding the log.
var clientErrorLimiter = rate.NewLimiter(rate.Every(2*time.Second), 20)

// HandleReportClientError
//
//	@summary writes an error that happened in a client to the server log.
//	@desc Client errors show in the server log with the prefix "client", next to the server errors.
//	@desc Returns false when the error was dropped because the client sends too many errors.
//	@route /api/v1/client-errors [POST]
//	@returns bool
func (h *Handler) HandleReportClientError(c echo.Context) error {
	type body struct {
		// Where the error happened, e.g. "mediastream-player" or "window"
		Source  string `json:"source"`
		Message string `json:"message"`
		// Optional details, e.g. a stack trace or the error data of the player
		Detail string `json:"detail"`
		// The page the client was on
		Url string `json:"url"`
	}

	// Check the limit first, so that dropped errors cost nothing to read
	if !clientErrorLimiter.Allow() {
		return h.RespondWithData(c, false)
	}

	c.Request().Body = http.MaxBytesReader(c.Response(), c.Request().Body, clientErrorMaxBodySize)

	var b body
	if err := c.Bind(&b); err != nil {
		return h.RespondWithError(c, err)
	}

	message := clientErrorLine(b.Message)
	if message == "" {
		message = "unknown error"
	}

	h.App.Logger.Error().
		Str("clientMessage", message).
		Str("source", clientErrorLine(b.Source)).
		Str("url", clientErrorLine(b.Url)).
		Str("clientId", clientErrorLine(getRequestClientId(c, ""))).
		Str("userAgent", clientErrorLine(c.Request().UserAgent())).
		Str("detail", truncateClientErrorField(b.Detail, clientErrorMaxDetailLength)).
		Msg("client: error")

	return h.RespondWithData(c, true)
}

// clientErrorLine returns a single-line field without control characters,
// so that a client cannot forge log lines or write terminal escape sequences.
func clientErrorLine(value string) string {
	value = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, value)
	return truncateClientErrorField(value, clientErrorMaxFieldLength)
}

func truncateClientErrorField(value string, maxLength int) string {
	value = strings.TrimSpace(strings.ToValidUTF8(value, ""))
	if len(value) <= maxLength {
		return value
	}
	value = value[:maxLength]
	for !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value + "…"
}
