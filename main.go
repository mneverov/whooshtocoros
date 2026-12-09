// Command whooshtocoros copies a MyWhoosh FIT file and names a Garmin Edge 530 as the device.
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const usage = "usage: whooshtocoros <input.fit> [output.fit]"

func main() { os.Exit(run(os.Args[1:], os.Stderr)) }

// run executes the command with args and returns the exit code.
func run(args []string, stderr io.Writer) int {
	var in, out string
	switch len(args) {
	case 1:
		// The default output is in the current directory, for example ride.fit gives ./ride-edge530.fit.
		in = args[0]
		base := filepath.Base(in)
		out = strings.TrimSuffix(base, filepath.Ext(base)) + "-edge530.fit"
	case 2:
		in, out = args[0], args[1]
	default:
		fmt.Fprintln(stderr, usage)
		return 1
	}
	if err := convertFile(in, out); err != nil {
		fmt.Fprintf(stderr, "whooshtocoros: %v\n", err)
		return 1
	}
	return 0
}

// convertFile converts the file in into the new file out.
// It never changes a file that exists, and it removes out after an error, so that no partial output stays.
func convertFile(in, out string) (err error) {
	// The tool opens the input first. Thus a missing input creates no output file.
	src, err := os.Open(in)
	if err != nil {
		return err
	}
	defer src.Close()

	// O_EXCL refuses a path that exists, also the input path and a dangling symlink.
	// The check and the creation are one atomic step.
	dst, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			dst.Close()
			os.Remove(out)
		}
	}()

	if err := convert(src, dst); err != nil {
		return fmt.Errorf("convert %s: %w", in, err)
	}
	if err := dst.Close(); err != nil {
		return fmt.Errorf("close %s: %w", out, err)
	}
	return nil
}
