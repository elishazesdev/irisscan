package domain

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// Database client errors.
var (
	ErrDatabaseConnectionFailed = errors.New("database connection failed")
)

// GraphQL client errors.
var (
	// ErrNotFound marks a response that matched no entity.
	ErrGraphQLNotFound = errors.New("graphql: not found")
	// ErrRateLimited marks a 429 or quota/rate-limit rejection.
	ErrGraphQLRateLimited = errors.New("graphql: rate limited")
	// ErrUnavailable marks a timeout, outage or other transport failure.
	ErrGraphQLUnavailable = errors.New("graphql: unavailable")
	// ErrPagination marks a broken cursor pagination loop.
	ErrGraphQLPagination = errors.New("graphql: pagination")
	// ErrValidation marks a query rejected by schema or syntax validation.
	ErrGraphQLValidation = errors.New("graphql: validation")
)

// Retryable reports whether the router should fall through to the next
// source: not-found, validation and context errors are final, everything
// else (rate limits, outages) is worth a retry elsewhere.
func GraphQLRetryable(err error) bool {
	if err == nil {
		return false
	}
	switch {
	case errors.Is(err, ErrGraphQLNotFound),
		errors.Is(err, ErrGraphQLValidation),
		errors.Is(err, context.Canceled),
		errors.Is(err, context.DeadlineExceeded):
		return false
	default:
		return true
	}
}

// ClassifyStatus classifies a non-200 HTTP response into a sentinel error,
// keeping the (truncated) body for diagnostics.
func GraphQLClassifyStatus(status int, body string) error {
	switch {
	case status == http.StatusTooManyRequests:
		return fmt.Errorf("%w: status 429: %s", ErrGraphQLRateLimited, body)
	case status >= 500 || status == http.StatusRequestTimeout:
		return fmt.Errorf("%w: status %d: %s", ErrGraphQLUnavailable, status, body)
	case strings.Contains(body, "VALIDATION_FAILED"),
		strings.Contains(body, "Syntax Error"):
		return fmt.Errorf("%w: status %d: %s", ErrGraphQLValidation, status, body)
	default:
		return fmt.Errorf("unexpected status %d: %s", status, body)
	}
}

// ClassifyMessage parses a GraphQL error message (HTTP 200 + errors[])
// into a sentinel error by its content.
func GraphQLClassifyMessage(msg string) error {
	m := strings.ToLower(msg)
	switch {
	case strings.Contains(m, "rate limit"),
		strings.Contains(m, "too many request"),
		strings.Contains(m, "quota"),
		strings.Contains(m, "usage limit"):
		return fmt.Errorf("%w: %s", ErrGraphQLRateLimited, msg)

	case strings.Contains(m, "not found"),
		strings.Contains(m, "does not exist"):
		return fmt.Errorf("%w: %s", ErrGraphQLNotFound, msg)

	case strings.Contains(m, "validation failed"),
		strings.Contains(m, "syntax error"),
		strings.Contains(m, "unknown field"):
		return fmt.Errorf("%w: %s", ErrGraphQLValidation, msg)

	case strings.Contains(m, "timeout"),
		strings.Contains(m, "timed out"),
		strings.Contains(m, "unavailable"),
		strings.Contains(m, "bad gateway"),
		strings.Contains(m, "connection reset"):
		return fmt.Errorf("%w: %s", ErrGraphQLUnavailable, msg)

	default:
		return fmt.Errorf("graphql error: %s", msg)
	}
}
