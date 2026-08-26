// Command tiv visualizes Terraform plans, state, and project summaries.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/myerscode/tiv/cmd"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cmd.Execute(ctx)
}
