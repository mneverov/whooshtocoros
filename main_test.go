package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// writeInput writes a synthetic FIT file to dir/name and returns the path and the content.
func writeInput(t *testing.T, dir, name string) (string, []byte) {
	t.Helper()
	b := encodeFIT(t, syntheticFIT(syntheticMesgs(defaultFileIDMesg())))
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return path, b
}

// assertConverted checks that the file at path is the converted form of in.
func assertConverted(t *testing.T, in []byte, path string) {
	t.Helper()
	out, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	assertSpoofed(t, in, out)
	assertSameExceptFileID(t, in, out)
}

// assertDirFiles checks that dir has exactly the files in want.
func assertDirFiles(t *testing.T, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("files in %s: got %v, want %v", dir, got, want)
	}
}

func TestRunUsage(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"no argument", nil},
		{"three arguments", []string{"a.fit", "b.fit", "c.fit"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stderr bytes.Buffer
			if code := run(tt.args, &stderr); code != 1 {
				t.Errorf("exit code: got %d, want 1", code)
			}
			if !strings.Contains(stderr.String(), "usage: whooshtocoros <input.fit> [output.fit]") {
				t.Errorf("stderr: got %q, want the usage message", stderr.String())
			}
		})
	}
}

func TestRunDefaultOutput(t *testing.T) {
	inDir, workDir := t.TempDir(), t.TempDir()
	in, content := writeInput(t, inDir, "ride.fit")
	t.Chdir(workDir)

	var stderr bytes.Buffer
	if code := run([]string{in}, &stderr); code != 0 {
		t.Fatalf("exit code: got %d, want 0, stderr: %s", code, stderr.String())
	}
	assertConverted(t, content, filepath.Join(workDir, "ride-edge530.fit"))
	assertDirFiles(t, workDir, "ride-edge530.fit")
}

func TestRunExplicitOutput(t *testing.T) {
	dir := t.TempDir()
	in, content := writeInput(t, dir, "ride.fit")
	out := filepath.Join(dir, "out.fit")

	var stderr bytes.Buffer
	if code := run([]string{in, out}, &stderr); code != 0 {
		t.Fatalf("exit code: got %d, want 0, stderr: %s", code, stderr.String())
	}
	assertConverted(t, content, out)
	assertDirFiles(t, dir, "out.fit", "ride.fit")

	// The mode of the output must follow the umask like a file from os.Create.
	ref, err := os.Create(filepath.Join(dir, "ref"))
	if err != nil {
		t.Fatal(err)
	}
	ref.Close()
	refInfo, err := os.Stat(ref.Name())
	if err != nil {
		t.Fatal(err)
	}
	outInfo, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := outInfo.Mode().Perm(), refInfo.Mode().Perm(); got != want {
		t.Errorf("output mode: got %v, want %v", got, want)
	}
}

func TestRunErrors(t *testing.T) {
	tests := []struct {
		name string
		// args returns the arguments for run and a text that stderr must contain. It can create files in dir.
		args func(t *testing.T, dir string) (args []string, wantErr string)
	}{
		{"input does not exist", func(t *testing.T, dir string) ([]string, string) {
			in := filepath.Join(dir, "missing.fit")
			return []string{in, filepath.Join(dir, "out.fit")}, in
		}},
		{"output exists", func(t *testing.T, dir string) ([]string, string) {
			in, _ := writeInput(t, dir, "ride.fit")
			out := filepath.Join(dir, "out.fit")
			if err := os.WriteFile(out, []byte("keep"), 0o644); err != nil {
				t.Fatal(err)
			}
			return []string{in, out}, out
		}},
		{"output is the input", func(t *testing.T, dir string) ([]string, string) {
			in, _ := writeInput(t, dir, "ride.fit")
			return []string{in, in}, in
		}},
		{"output directory does not exist", func(t *testing.T, dir string) ([]string, string) {
			in, _ := writeInput(t, dir, "ride.fit")
			out := filepath.Join(dir, "missing", "out.fit")
			return []string{in, out}, out
		}},
		{"conversion fails", func(t *testing.T, dir string) ([]string, string) {
			in := filepath.Join(dir, "ride.fit")
			if err := os.WriteFile(in, []byte("this is not a FIT file"), 0o644); err != nil {
				t.Fatal(err)
			}
			return []string{in, filepath.Join(dir, "out.fit")}, "not a FIT file"
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			args, wantErr := tt.args(t, dir)
			before := snapshot(t, dir)

			var stderr bytes.Buffer
			if code := run(args, &stderr); code != 1 {
				t.Errorf("exit code: got %d, want 1", code)
			}
			if !strings.Contains(stderr.String(), wantErr) {
				t.Errorf("stderr: got %q, want a text with %q", stderr.String(), wantErr)
			}
			// The files must stay as before: no output file, no partial output, no change.
			if after := snapshot(t, dir); !maps.Equal(after, before) {
				t.Errorf("files changed:\ngot  %v\nwant %v", after, before)
			}
		})
	}
}

// snapshot returns the name of each file in dir with its size and a short hash of its content.
// The hash finds a change of the content. The test output does not show the raw content.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		files[e.Name()] = fmt.Sprintf("%d bytes, sha256 %x", len(b), sha256.Sum256(b))
	}
	return files
}

// TestBinary builds the shipped binary and runs it on a synthetic file.
func TestBinary(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "whooshtocoros")
	if b, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, b)
	}
	in, content := writeInput(t, dir, "ride.fit")
	out := filepath.Join(dir, "out.fit")
	if b, err := exec.Command(bin, in, out).CombinedOutput(); err != nil {
		t.Fatalf("run binary: %v\n%s", err, b)
	}
	assertConverted(t, content, out)
}
