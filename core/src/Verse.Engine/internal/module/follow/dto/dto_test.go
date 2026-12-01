package dto

import (
	"regexp"
	"testing"
)

// 防复辟护栏：Follow 错误码必须语义化，禁止回到 ERR 16611 这类数字暗号。
func TestErrorCodesAreSemantic(t *testing.T) {
	codePattern := regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
	for name, code := range map[string]string{
		"follow not allowed":       ErrFollowNotAllowed,
		"cannot follow self":       ErrCannotFollowSelf,
		"follow request not found": ErrFollowRequestNotFound,
		"already following":        ErrAlreadyFollowing,
		"not following":            ErrNotFollowing,
	} {
		if !codePattern.MatchString(code) {
			t.Errorf("%s: %q is not a semantic error code", name, code)
		}
	}
}
