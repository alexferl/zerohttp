package zhtest

import (
	"flag"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckGolden(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.golden")
	got := []byte("hello\nworld\n")

	AssertNoError(t, checkGolden(got, path, true))
	AssertNoError(t, checkGolden(got, path, false))

	err := checkGolden([]byte("hello\nthere\n"), path, false)
	AssertError(t, err)
	AssertContains(t, err.Error(), "line 2")
	AssertContains(t, err.Error(), "- world")
	AssertContains(t, err.Error(), "+ there")
}

func TestCheckGoldenMissing(t *testing.T) {
	err := checkGolden([]byte("x"), filepath.Join(t.TempDir(), "missing.golden"), false)
	AssertError(t, err)
	AssertContains(t, err.Error(), "does not exist")
}

func TestGoldenPath(t *testing.T) {
	AssertEqual(t, filepath.Join("testdata", "x.golden"), goldenPath("x"))
	AssertEqual(t, filepath.Join("testdata", "x.golden"), goldenPath("x.golden"))
	AssertEqual(t, filepath.Join("testdata", "sub", "x.golden"), goldenPath("sub/x"))
	AssertEqual(t, filepath.Join("custom", "x.golden"), goldenPath("x", WithGoldenDir("custom")))
}

func TestAssertGolden(t *testing.T) {
	dir := t.TempDir()

	w := httptest.NewRecorder()
	w.Body.WriteString("hello\n")

	AssertNoError(t, checkGolden(w.Body.Bytes(), goldenPath("response", WithGoldenDir(dir)), true))
	AssertGolden(t, w, "response", WithGoldenDir(dir))
	AssertGoldenString(t, "hello\n", "response", WithGoldenDir(dir))
	AssertGoldenBytes(t, []byte("hello\n"), "response.golden", WithGoldenDir(dir))
}

func TestTextDiff(t *testing.T) {
	AssertEqual(t, "", textDiff([]byte("a\nb"), []byte("a\nb")))

	diff := textDiff([]byte("a\nb\nc"), []byte("a\nx\nc"))
	AssertContains(t, diff, "line 2")
	AssertContains(t, diff, "- b")
	AssertContains(t, diff, "+ x")

	diff = textDiff([]byte("a"), []byte("a\nb"))
	AssertContains(t, diff, "+ b")

	diff = textDiff([]byte("a\nb"), []byte("a"))
	AssertContains(t, diff, "- b")
	AssertContains(t, diff, "+ <missing>")

	diff = textDiff([]byte(strings.Repeat("a\n", 25)), []byte(strings.Repeat("b\n", 25)))
	AssertContains(t, diff, "...")
}

func TestAssertGoldenUpdate(t *testing.T) {
	dir := t.TempDir()

	old := *updateFlag
	*updateFlag = true
	t.Cleanup(func() { *updateFlag = old })

	AssertGoldenString(t, "hello\n", "new", WithGoldenDir(dir))

	data, err := os.ReadFile(goldenPath("new", WithGoldenDir(dir)))
	AssertNoError(t, err)
	AssertEqual(t, "hello\n", string(data))
}

func TestCheckGoldenWriteError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "asdir")
	AssertNoError(t, os.Mkdir(path, 0o755))

	AssertError(t, checkGolden([]byte("x"), path, true))
}

func TestCheckGoldenDirectoryErrors(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	AssertNoError(t, os.WriteFile(file, []byte("x"), 0o644))

	AssertError(t, checkGolden([]byte("x"), filepath.Join(file, "child", "x.golden"), true))
	AssertError(t, checkGolden([]byte("x"), dir, false))
}

func TestUpdating(t *testing.T) {
	for _, v := range []string{"1", "true", "yes", "TRUE"} {
		t.Run(v, func(t *testing.T) {
			t.Setenv("ZHTEST_UPDATE", v)
			AssertTrue(t, updating())
		})
	}

	t.Run("user-defined update flag is ignored", func(t *testing.T) {
		old := flag.CommandLine
		fs := flag.NewFlagSet("test", flag.ContinueOnError)
		fs.Bool("update", true, "")
		flag.CommandLine = fs
		t.Cleanup(func() { flag.CommandLine = old })

		t.Setenv("ZHTEST_UPDATE", "")
		AssertFalse(t, updating())
	})
}
