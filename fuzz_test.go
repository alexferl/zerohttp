package zerohttp

import (
	"bytes"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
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
		_ = Bind.Multipart(req, &v, WithMaxMemory(1<<20))
	})
}

func FuzzBindMediaType(f *testing.F) {
	f.Add("application/json")
	f.Add("APPLICATION/JSON; charset=utf-8")
	f.Add("application/vnd.api+json")
	f.Add("application/x-www-form-urlencoded")
	f.Add("multipart/form-data; boundary=b")
	f.Add("application/xml")
	f.Add("text/plain")
	f.Add("application/json; =")
	f.Add("")
	f.Add("   ")

	f.Fuzz(func(t *testing.T, contentType string) {
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"Alice"}`))
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}

		var v struct {
			Name string `json:"name"`
		}
		err := BindAndValidate(req, &v)

		var supported bool
		if strings.TrimSpace(contentType) == "" {
			// No content type on a non-GET/HEAD request binds JSON.
			supported = true
		} else if mediaType, _, parseErr := mime.ParseMediaType(contentType); parseErr == nil {
			switch {
			case mediaType == "application/json", strings.HasSuffix(mediaType, "+json"):
				supported = true
			case mediaType == "application/x-www-form-urlencoded":
				// The body is JSON, so parsing succeeds and binds empty values.
				supported = true
			case mediaType == "multipart/form-data":
				// The body either contains no parts (parsed as an empty form)
				// or fails as a bind error.
				if err != nil && !IsBindError(err) {
					t.Fatalf("multipart parse failure should be a bind error, got %v", err)
				}
				supported = true
			}
		}

		if !supported && !IsUnsupportedMediaTypeError(err) {
			t.Fatalf("content type %q should be unsupported, got %v", contentType, err)
		}
	})
}

func FuzzBindFormValues(f *testing.F) {
	f.Add("name", "Alice")
	f.Add("age", "30")
	f.Add("age", "not-a-number")
	f.Add("label", "x")
	f.Add("unknown", "x")
	f.Add("", "")

	f.Fuzz(func(t *testing.T, key, value string) {
		type Deep struct {
			Name string `form:"name"`
			Age  int    `form:"age"`
		}
		type Nested struct {
			*Deep
			Extra string `form:"extra"`
		}
		type Label string

		var dst struct {
			Nested
			Label Label `form:"label"`
		}

		values := url.Values{key: {value}}
		// Both policies must handle arbitrary input without panicking.
		_ = bindValues(values, &dst, "form", bindConfig{unknownFields: UnknownFieldsIgnore})
		_ = bindValues(values, &dst, "form", bindConfig{unknownFields: UnknownFieldsReject})
	})
}
