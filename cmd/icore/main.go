// Command icore is the iCORE command-line tool.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/nirmal-ilink/icore-cli/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	// The first Ctrl-C cancels the command, which then stops cleanly; once that has
	// happened, restore the default handler so a second Ctrl-C ends the process at once.
	go func() {
		<-ctx.Done()
		stop()
	}()
	code := cli.Execute(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
