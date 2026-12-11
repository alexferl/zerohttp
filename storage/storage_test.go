package storage

import (
	"errors"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestErrLockNotSupported(t *testing.T) {
	zhtest.AssertNotNil(t, ErrLockNotSupported)
	zhtest.AssertTrue(t, errors.Is(ErrLockNotSupported, ErrLockNotSupported))
}
