package dto

import (
	"regexp"
	"testing"
)

// 防复辟护栏：Note 错误码必须语义化，禁止回到 ERR 17311 这类数字暗号。
func TestErrorCodesAreSemantic(t *testing.T) {
	codePattern := regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
	for name, code := range map[string]string{
		"note not found":  ErrNoteNotFound,
		"note deleted":    ErrNoteDeleted,
		"note forbidden":  ErrNoteForbidden,
		"invalid content": ErrInvalidContent,
		"invalid poll":    ErrInvalidPoll,
	} {
		if !codePattern.MatchString(code) {
			t.Errorf("%s: %q is not a semantic error code", name, code)
		}
	}
}
