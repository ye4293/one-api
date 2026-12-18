package controller

import (
	"net/url"
	"strings"
)

type redactedChannelKeyError struct {
	message string
	cause   error
}

func (e *redactedChannelKeyError) Error() string { return e.message }
func (e *redactedChannelKeyError) Unwrap() error { return e.cause }

// redactChannelKeyError 保护含密钥 URL 的请求错误，保留错误链用于判断超时等原因。
func redactChannelKeyError(err error, key string) error {
	if err == nil || key == "" {
		return err
	}
	const redacted = "***REDACTED***"
	message := strings.NewReplacer(
		url.QueryEscape(key), redacted,
		url.PathEscape(key), redacted,
		key, redacted,
	).Replace(err.Error())
	if message == err.Error() {
		return err
	}
	return &redactedChannelKeyError{message: message, cause: err}
}
