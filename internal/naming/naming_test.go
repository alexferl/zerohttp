package naming

import (
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestSnakeCase(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"Name", "name"},
		{"UserName", "user_name"},
		{"EmailAddress", "email_address"},
		{"ID", "i_d"},
		{"UserID", "user_i_d"},
		{"HTTPServer", "h_t_t_p_server"},
		{"Simple", "simple"},
		{"A", "a"},
		{"", ""},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			zhtest.AssertEqual(t, tt.expected, SnakeCase(tt.input))
		})
	}
}
