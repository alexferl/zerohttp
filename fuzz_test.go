package zerohttp

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func FuzzBindJSON(f *testing.F) {
	f.Add([]byte(`{"name":"Alice","age":30}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`null`))
	f.Add([]byte(`{`))
	f.Add([]byte(`{"name":42}`))

	f.Fuzz(func(t *testing.T, data []byte) {
		var v struct {
			Name string `json:"name"`
			Age  int    `json:"age"`
		}
		_ = Bind.JSON(bytes.NewReader(data), &v)
	})
}

func FuzzBindJSONTrailing(f *testing.F) {
	f.Add([]byte(""))
	f.Add([]byte(" "))
	f.Add([]byte(" \t\r\n"))
	f.Add([]byte(" {}"))
	f.Add([]byte(" garbage"))
	f.Add([]byte(` {"name":"Alice"} `))

	const value = `{"name":"Alice"}`

	f.Fuzz(func(t *testing.T, tail []byte) {
		var v struct {
			Name string `json:"name"`
		}
		input := append([]byte(value), tail...)
		err := Bind.JSON(bytes.NewReader(input), &v)

		whitespaceOnly := true
		for _, c := range tail {
			if c != ' ' && c != '\t' && c != '\r' && c != '\n' {
				whitespaceOnly = false
				break
			}
		}
		if whitespaceOnly {
			if err != nil {
				t.Fatalf("trailing whitespace rejected: %v", err)
			}
			return
		}
		if err == nil {
			t.Fatalf("trailing data %q was accepted", tail)
		}
	})
}

func FuzzRouter(f *testing.F) {
	router := NewRouter()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})

	router.GET("/", handler)
	router.GET("/users/{id}", handler)
	router.GET("/files/{path...}", handler)
	router.GET("/static/{$}", handler)
	router.POST("/users", handler)

	f.Add("/")
	f.Add("/users/42")
	f.Add("/files/a/b/c")
	f.Add("/static/")
	f.Add("/unknown")
	f.Add("")

	f.Fuzz(func(t *testing.T, path string) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.URL.Path = path
		req.RequestURI = path

		router.ServeHTTP(httptest.NewRecorder(), req)
	})
}

func FuzzMultipart(f *testing.F) {
	f.Add([]byte("--b\r\nContent-Disposition: form-data; name=\"name\"\r\n\r\nAlice\r\n--b--\r\n"))
	f.Add([]byte("--b\r\nContent-Disposition: form-data; name=\"age\"\r\n\r\n30\r\n--b--\r\n"))
	f.Add([]byte("--b--\r\n"))
	f.Add([]byte("not multipart"))

	f.Fuzz(func(t *testing.T, data []byte) {
		req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(data))
		req.Header.Set("Content-Type", "multipart/form-data; boundary=b")

		var v struct {
			Name string `form:"name"`
			Age  int    `form:"age"`
		}
		_ = Bind.MultipartForm(req, &v, 1<<20)
	})
}
