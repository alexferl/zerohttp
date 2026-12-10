package status

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/alexferl/zerohttp/zhtest"
)

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		code    int
		wantErr bool
	}{
		{"negative", -1, true},
		{"zero", 0, true},
		{"below range", 99, true},
		{"minimum", 100, false},
		{"ok", 200, false},
		{"maximum", 599, false},
		{"above range", 600, true},
		{"very large", 1000, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Validate(tt.code)
			if tt.wantErr {
				zhtest.AssertError(t, err)
				return
			}
			zhtest.AssertNoError(t, err)
		})
	}
}

func TestBodyAllowed(t *testing.T) {
	tests := []struct {
		code int
		want bool
	}{
		{http.StatusContinue, false},
		{http.StatusEarlyHints, false},
		{199, false},
		{http.StatusOK, true},
		{http.StatusNoContent, false},
		{http.StatusResetContent, false},
		{http.StatusNotModified, false},
		{http.StatusPermanentRedirect, true},
		{http.StatusInternalServerError, true},
	}

	for _, tt := range tests {
		t.Run(strconv.Itoa(tt.code), func(t *testing.T) {
			zhtest.AssertEqual(t, tt.want, BodyAllowed(tt.code))
		})
	}
}
