package main

import (
	"context"
	"fmt"
	"os"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(2)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	var err error
	switch os.Args[1] {
	case "push":
		err = runPush(ctx, os.Args[2:])
	case "sync":
		err = runSync(ctx, os.Args[2:])
	case "keygen":
		err = runKeygen(ctx, os.Args[2:])
	case "dlq-replay":
		err = runDLQReplay(ctx, os.Args[2:])
	default:
		printUsage()
		os.Exit(2)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "depotctl %s failed: %v\n", os.Args[1], err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Fprintln(os.Stderr, "Usage: depotctl <push|sync|keygen|dlq-replay> [flags]")
}
