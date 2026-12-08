package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const version = "0.5.3"

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "image-compare-mcp:", err)
		os.Exit(1)
	}
}

func run(args []string, in io.Reader, out, stderr io.Writer) error {
	flags := flag.NewFlagSet("image-compare-mcp", flag.ContinueOnError)
	flags.SetOutput(stderr)

	var allowed []string
	flags.Func("allow-root", "Additional absolute directory from which to read images (repeatable)", func(path string) error {
		allowed = append(allowed, path)
		return nil
	})
	dshPath := flags.String("dsh-attachments", "", "Absolute path to DSH attachments/v1/objects for attachment IDs and object paths")
	diagnostics := flags.String("diagnostics", "", "Append local MCP event metadata to this file")
	showVersion := flags.Bool("version", false, "Print the version and exit")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() > 0 {
		return errors.New("unexpected positional arguments")
	}
	if *showVersion {
		_, err := fmt.Fprintln(out, version)
		return err
	}

	defaults := []string{os.TempDir()}
	codexHome := os.Getenv("CODEX_HOME")
	if codexHome == "" {
		if home, err := os.UserHomeDir(); err == nil {
			codexHome = filepath.Join(home, ".codex")
		}
	}
	if filepath.IsAbs(codexHome) {
		defaults = append(defaults, filepath.Join(codexHome, "tmp"))
	}
	store, err := newImageStore(defaults, allowed, *dshPath)
	if err != nil {
		return err
	}
	defer store.close()

	service := server{images: store}
	if *diagnostics != "" {
		log, err := os.OpenFile(*diagnostics, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			return fmt.Errorf("open diagnostics: %w", err)
		}
		defer log.Close()
		service.diagnostics = log
	}
	return service.serve(in, out)
}
