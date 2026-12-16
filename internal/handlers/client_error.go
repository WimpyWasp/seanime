package handlers

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/labstack/echo/v4"
	"golang.org/x/time/rate"
)

const (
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

	var b body
	if err := c.Bind(&b); err != nil {
		return h.RespondWithError(c, err)
	}

	if !clientErrorLimiter.Allow() {
		return h.RespondWithData(c, false)
	}

	message := truncateClientErrorField(b.Message, clientErrorMaxFieldLength)
	if message == "" {
		message = "unknown error"
	}

	h.App.Logger.Error().
		Str("source", truncateClientErrorField(b.Source, clientErrorMaxFieldLength)).
		Str("url", truncateClientErrorField(b.Url, clientErrorMaxFieldLength)).
		Str("clientId", getRequestClientId(c, "")).
		Str("userAgent", truncateClientErrorField(c.Request().UserAgent(), clientErrorMaxFieldLength)).
		Str("detail", truncateClientErrorField(b.Detail, clientErrorMaxDetailLength)).
		Msg("client: " + message)

	return h.RespondWithData(c, true)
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
