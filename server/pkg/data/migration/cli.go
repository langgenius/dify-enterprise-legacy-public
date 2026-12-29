package migration

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// RunCLI shares flags, shutdown handling and execution between both binaries.
// load owns config cleanup, including on errors. Results go to stdout.
func RunCLI(args []string, stdout io.Writer, load func(string) (*Runner, func(), error)) error {
	if len(args) == 0 || (args[0] != "up" && args[0] != "check" && args[0] != "status") {
		return errors.New("usage: migrate up|check|status [-conf <path>]")
	}
	f := flag.NewFlagSet("migrate "+args[0], flag.ContinueOnError)
	// Images ship an env-templated config at this path, so operators only set DB_* variables.
	path := f.String("conf", "/app/config.yaml", "configuration path")
	timeout := f.Duration("timeout", 15*time.Minute, "overall migration deadline including lock acquisition")
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	r, cleanup, err := load(*path)
	if cleanup != nil {
		defer cleanup()
	}
	if err != nil {
		return err
	}
	defer r.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	ctx, deadline := context.WithTimeout(ctx, *timeout)
	defer deadline()
	switch args[0] {
	case "up":
		applied, err := r.up(ctx)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, r.upResult(applied))
		return err
	case "check":
		return r.Check(ctx)
	default:
		s, err := r.Status(ctx)
		if err != nil {
			return err
		}
		return json.NewEncoder(stdout).Encode(s)
	}
}
