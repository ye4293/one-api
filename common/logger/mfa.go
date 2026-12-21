package logger

import (
	"io"

	"github.com/songquanpeng/one-api/common/auditlog"
)

type mfaRedactingWriter struct {
	writer io.Writer
}

// RedactMFAWriter 保护框架异常日志，避免请求头和异常详情绕过应用日志脱敏。
func RedactMFAWriter(writer io.Writer) io.Writer {
	return &mfaRedactingWriter{writer: writer}
}

func (w *mfaRedactingWriter) Write(data []byte) (int, error) {
	redacted := []byte(auditlog.RedactMFA(string(data)))
	if n, err := w.writer.Write(redacted); err != nil {
		return 0, err
	} else if n != len(redacted) {
		return 0, io.ErrShortWrite
	}
	return len(data), nil
}
