// Command brotli writes the Brotli form of a WebAssembly asset, served with Content-Encoding: br;
// it is the in-tree substitute for the brotli CLI, pinned by the tools module.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/andybalholm/brotli"
)

// errPrefix names the command before each error it writes.
const errPrefix = "brotli:"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is main without the process exit, so tests can drive it in-process.
func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("brotli", flag.ContinueOnError)
	flags.SetOutput(stderr)
	quality := flags.Int("q", brotli.BestCompression, "compression quality, 0 to 11")
	output := flags.String("o", "", "output file (default <input>.br)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 1 {
		fmt.Fprintln(stderr, "usage: brotli [-q quality] [-o output] <input>")
		return 2
	}
	input := flags.Arg(0)
	if *quality < brotli.BestSpeed || *quality > brotli.BestCompression {
		fmt.Fprintf(stderr, "brotli: quality %d is outside %d to %d\n", *quality, brotli.BestSpeed, brotli.BestCompression)
		return 2
	}
	data, err := os.ReadFile(input) // #nosec G304 -- the asset the caller names
	if err != nil {
		fmt.Fprintln(stderr, errPrefix, err)
		return 1
	}
	path := *output
	if path == "" {
		path = input + ".br"
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644) // #nosec G304 G302 -- the output the caller names, a served asset meant to be readable
	if err != nil {
		fmt.Fprintln(stderr, errPrefix, err)
		return 1
	}
	writer := brotli.NewWriterLevel(file, *quality)
	_, writeErr := writer.Write(data)
	closeErr := writer.Close()
	if err := file.Close(); writeErr == nil {
		writeErr = err
	}
	if writeErr == nil {
		writeErr = closeErr
	}
	if writeErr != nil {
		fmt.Fprintln(stderr, errPrefix, writeErr)
		return 1
	}
	fmt.Fprintf(stdout, "wrote %s (%d bytes) from %s (%d bytes)\n", path, fileSize(path), input, len(data))
	return 0
}

// fileSize is the written file's size, for the report; a file that cannot be
// statted reports -1 rather than failing a compression that already finished.
func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return -1
	}
	return info.Size()
}
