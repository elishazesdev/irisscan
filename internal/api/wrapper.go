package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/elishazesdev/irisscan/internal/domain"
	"github.com/elishazesdev/irisscan/pkg/session"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
)

// ApiError provides a global way for all handlers to deal with exceptions.
// A handler never writes a failure itself: it returns an *ApiError and wrapper
// renders it — an HTML error page when TemplateName is set, the JSON error
// contract otherwise. The cause (Err) goes to the log only.
type ApiError struct {
	Code    int    `json:"-"`
	Message string `json:"message"` // for user (what happened?)
	Err     error  `json:"-"`       // user should'n seen this field!
	// TemplateName is the .tmpl to render for an HTML route; empty → JSON.
	TemplateName string `json:"-"`
	// TemplateData is the gin.H of that render; the wrapper injects "error"
	// and "code" into it before rendering.
	TemplateData gin.H `json:"-"`
}

func (ae *ApiError) Error() string {
	if ae.Err != nil {
		return ae.Err.Error()
	}

	return ae.Message
}

func (ae *ApiError) Unwrap() error {
	return ae.Err
}

// ApiHandler is a handler that only reads and returns: success is a nil
// *ApiError, every failure is an *ApiError the wrapper turns into a response.
type ApiHandler func(c *gin.Context) *ApiError

// wrap adapts an ApiHandler to gin: the handler returns errors, this wrapper
// logs them and writes the response.
func (d *deps) wrap(handler ApiHandler) gin.HandlerFunc {
	return wrapper(handler, d.logger)
}

// Wrapper that allows handlers to return an error.
func wrapper(handler ApiHandler, lg *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		apiErr := handler(c)
		if apiErr == nil {
			return
		}
		logAPIError(c, apiErr, lg)

		if len(apiErr.TemplateName) != 0 {
			data := apiErr.TemplateData
			if data == nil {
				data = gin.H{} // no data
			}

			// warn: do not past into 'error' true error, msg only
			data["error"] = apiErr.Message
			data["code"] = apiErr.Code

			c.HTML(apiErr.Code, apiErr.TemplateName, data)
			c.Abort()
			return
		}

		// JSON error contract: {"error": {"code": ..., "message": ...}}.
		writeJSON(c, apiErr.Code, errorBody{
			Error: errorDetail{Code: errorCode(apiErr.Code), Message: apiErr.Message},
		})
		c.Abort()
	}
}

// writeError answers with the JSON error contract. It is used by the
// middlewares, which run outside the handler wrapper.
func writeError(c *gin.Context, status int, msg string) {
	writeJSON(c, status, errorBody{
		Error: errorDetail{Code: errorCode(status), Message: msg},
	})
}

// badRequest marks err as rejected client input (400). msg, when non-empty,
// replaces the user-facing message; the cause still goes to the log.
func badRequest(err error, msg ...string) *ApiError {
	m := err.Error()
	if len(msg) > 0 && msg[0] != "" {
		m = msg[0]
	}
	return &ApiError{Code: http.StatusBadRequest, Message: m, Err: err}
}

// notFound is a routine miss (404): nothing failed, the resource simply is
// not there, so there is no cause to log.
func notFound(msg string) *ApiError {
	return &ApiError{Code: http.StatusNotFound, Message: msg}
}

var (
	ErrEmptyRequestBody = errors.New("empty request body")
)

// toApiError converts a failure from a store, a decoder or a body reader into
// the ApiError the wrapper renders. An *ApiError passes through unchanged, so
// handlers can pre-classify a failure (badRequest, notFound) and still route it
// through here.
func toApiError(err error, msg ...string) *ApiError {
	if err == nil {
		return nil
	}

	var userMsg string
	if len(msg) > 0 && msg[0] != "" {
		userMsg = msg[0]
	}

	var appErr *ApiError
	if errors.As(err, &appErr) {
		return appErr
	}

	if errors.Is(err, io.EOF) {
		if len(userMsg) == 0 {
			userMsg = "empty request, nothing to do"
		}
		return &ApiError{
			Code:    http.StatusBadRequest,
			Message: userMsg,
			Err:     ErrEmptyRequestBody,
		}
	}

	var errs validator.ValidationErrors
	if errors.As(err, &errs) {
		msg := make([]string, 0, len(errs))
		for _, f := range errs {
			msg = append(msg, f.Field()+": "+f.Tag())
		}

		return &ApiError{
			Code:    http.StatusUnprocessableEntity,
			Message: strings.Join(msg, ", "),
			Err:     err,
		}
	}

	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) {
		return &ApiError{
			Code: http.StatusBadRequest,
			Message: fmt.Sprintf("error type: in field '%s' expected type '%s', but got invalid value",
				typeErr.Field, typeErr.Type.String()),
			Err: err,
		}
	}

	var syntaxError *json.SyntaxError
	if errors.As(err, &syntaxError) {
		return &ApiError{
			Code:    http.StatusBadRequest,
			Message: fmt.Sprintf("json syntax error: incorrect format on field %d", syntaxError.Offset),
			Err:     err,
		}
	}

	// the body was cut off by http.MaxBytesReader. The surface is GET-only
	// today, so nothing reads a body; the first non-GET route must wrap
	// c.Request.Body with http.MaxBytesReader before reading it — this branch
	// is what its 413 lands in.
	var maxBytesError *http.MaxBytesError
	if errors.As(err, &maxBytesError) {
		if userMsg == "" {
			userMsg = "request body too large"
		}
		return &ApiError{
			Code:    http.StatusRequestEntityTooLarge,
			Message: userMsg,
			Err:     err,
		}
	}

	switch {
	case errors.Is(err, domain.ErrDatabaseConnectionFailed):
		if len(userMsg) == 0 {
			userMsg = "At the moment, the service is temporarily unavailable. Please try again later."
		}
		return &ApiError{
			Code:    http.StatusServiceUnavailable,
			Message: userMsg,
			Err:     err,
		}
	default:
		if len(userMsg) == 0 {
			// The contract fixes the 500 message: the real cause is wrapped
			// (not dropped) so the production log shows it behind the opaque
			// user-facing text.
			userMsg = msgInternal
		}
		return &ApiError{
			Code:    http.StatusInternalServerError,
			Message: userMsg,
			Err:     fmt.Errorf("internal server error: %w", err),
		}
	}
}

// toHTMLApiError attaches the error page of an HTML route to err: the wrapper
// renders templateName with templateData instead of the JSON contract. err is
// converted the same way as anywhere else, so an already classified *ApiError
// keeps its status and message.
func toHTMLApiError(err error, templateName string, templateData gin.H, msg ...string) *ApiError {
	appErr := toApiError(err, msg...)
	if appErr != nil {
		appErr.TemplateName = templateName
		appErr.TemplateData = templateData
	}
	return appErr
}

// logAPIError keeps the cause of every failed request in the production log:
// 5xx are bugs or broken infrastructure (error), 401/403/429 are likely abuse
// (warn), other 4xx are rejected input or database constraint violations
// (warn) and 404 is routine (info). The request context goes to slog, so all
// log records of one request stay correlatable.
func logAPIError(c *gin.Context, apiErr *ApiError, lg *slog.Logger) {
	ctx := c.Request.Context()

	attrs := []any{
		slog.Int("status", apiErr.Code),
		slog.String("method", c.Request.Method),
		slog.String("path", c.Request.URL.Path),
		slog.String("ip", c.ClientIP()),
	}
	if userId, ok := session.UserId(c); ok {
		attrs = append(attrs, slog.String("user_id", userId))
	}
	if apiErr.Err != nil {
		attrs = append(attrs, slog.Any("error", apiErr.Err))
	} else {
		attrs = append(attrs, slog.String("message", apiErr.Message))
	}

	switch {
	case apiErr.Code >= http.StatusInternalServerError:
		lg.ErrorContext(ctx, "request failed", attrs...)
	case apiErr.Code == http.StatusUnauthorized,
		apiErr.Code == http.StatusForbidden,
		apiErr.Code == http.StatusTooManyRequests:
		lg.WarnContext(ctx, "requests denied", attrs...)
	case apiErr.Code == http.StatusNotFound:
		lg.DebugContext(ctx, "request not found", attrs...)
	default:
		lg.WarnContext(ctx, "request rejected", attrs...)
	}
}
