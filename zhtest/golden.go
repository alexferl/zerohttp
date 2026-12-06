package zhtest

import (
	"bytes"
	"flag"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// goldenRoot is the directory where golden files are stored, relative to the
// package under test.
var goldenRoot = "testdata"

// updateFlag enables golden file and fixture updates. It is registered as
// -zhtest.update so it cannot collide with a flag defined by the test binary.
var updateFlag = flag.Bool("zhtest.update", false, "update zhtest golden files and HTTP fixtures")

// updating reports whether golden files and fixtures should be rewritten.
// It honors -zhtest.update, a user-defined -update flag, and the
// ZHTEST_UPDATE environment variable.
func updating() bool {
	if updateFlag != nil && *updateFlag {
		return true
	}
	if f := flag.Lookup("update"); f != nil {
		if g, ok := f.Value.(flag.Getter); ok {
			if v, ok := g.Get().(bool); ok && v {
				return true
			}
		}
	}
	switch strings.ToLower(os.Getenv("ZHTEST_UPDATE")) {
	case "1", "true", "yes":
		return true
	}
	return false
}

// goldenPath returns the path for a golden file name. The .golden extension
// is added when the name does not already have it.
func goldenPath(name string) string {
	if !strings.HasSuffix(name, ".golden") {
		name += ".golden"
	}
	return filepath.Join(goldenRoot, name)
}

// AssertGolden compares the response body with testdata/<name>.golden.
//
// Run the test with -zhtest.update (or ZHTEST_UPDATE=1) to create or update
// the file. A user-defined -update flag is honored as well.
//
// Example:
//
//	zhtest.AssertGolden(t, w, "get_user")
func AssertGolden(t testing.TB, w *httptest.ResponseRecorder, name string) {
	t.Helper()
	AssertGoldenBytes(t, w.Body.Bytes(), name)
}

// AssertGoldenString compares got with testdata/<name>.golden.
//
// Example:
//
//	zhtest.AssertGoldenString(t, w.Body.String(), "index")
func AssertGoldenString(t testing.TB, got string, name string) {
	t.Helper()
	AssertGoldenBytes(t, []byte(got), name)
}

// AssertGoldenBytes compares got with testdata/<name>.golden.
//
// The comparison is byte-for-byte, so trailing newlines matter. Use
// AssertGoldenString for text and AssertGolden for response bodies.
func AssertGoldenBytes(t testing.TB, got []byte, name string) {
	t.Helper()

	path := goldenPath(name)
	update := updating()
	if err := checkGolden(got, path, update); err != nil {
		t.Error(err)
		return
	}
	if update {
		t.Logf("updated golden file %s", path)
	}
}

// checkGolden compares got with the golden file at path, writing the file
// when update is true.
func checkGolden(got []byte, path string, update bool) error {
	if update {
		if dir := filepath.Dir(path); dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return fmt.Errorf("zhtest: create golden directory %s: %w", dir, err)
			}
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			return fmt.Errorf("zhtest: write golden file %s: %w", path, err)
		}
		return nil
	}

	want, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("zhtest: golden file %s does not exist; run go test -zhtest.update or set ZHTEST_UPDATE=1 to create it", path)
		}
		return fmt.Errorf("zhtest: read golden file %s: %w", path, err)
	}

	if !bytes.Equal(want, got) {
		return fmt.Errorf("zhtest: golden file %s mismatch%s", path, textDiff(want, got))
	}
	return nil
}

// textDiff returns a compact line diff of want and got, showing the first
// differing line with a small amount of context.
func textDiff(want, got []byte) string {
	const maxLines = 20

	wl := strings.Split(string(want), "\n")
	gl := strings.Split(string(got), "\n")

	first := 0
	for first < len(wl) && first < len(gl) && wl[first] == gl[first] {
		first++
	}
	if first == len(wl) && first == len(gl) {
		return ""
	}

	var b strings.Builder
	fmt.Fprintf(&b, "\nfirst difference at line %d", first+1)

	for i := max(first-2, 0); i < first; i++ {
		fmt.Fprintf(&b, "\n  %s", wl[i])
	}

	lines := 0
	for i := first; i < len(wl) || i < len(gl); i++ {
		var w, g string
		if i < len(wl) {
			w = wl[i]
		}
		if i < len(gl) {
			g = gl[i]
		}
		if w == g {
			continue
		}
		if lines == maxLines {
			b.WriteString("\n  ...")
			break
		}
		if i < len(wl) {
			fmt.Fprintf(&b, "\n- %s", w)
		} else {
			b.WriteString("\n- <missing>")
		}
		if i < len(gl) {
			fmt.Fprintf(&b, "\n+ %s", g)
		} else {
			b.WriteString("\n+ <missing>")
		}
		lines++
	}

	return b.String()
}
