package main

import (
	"cmp"
	"context"
	"flag"
	"gitea-ext/pkg/runner"
	"log"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	path := flag.String("config", cmp.Or(os.Getenv("RUNNER_CONFIG"), "runner.json"), "runner JSON configuration")
	flag.Parse()
	cfg, e := runner.LoadConfig(*path)
	if e != nil {
		log.Fatal("Cannot load runner configuration")
	}
	d, e := runner.NewDaemon(cfg, nil)
	if e != nil {
		log.Fatal(e)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if e = d.Run(ctx); e != nil && ctx.Err() == nil {
		log.Fatal("Runner startup failed")
	}
}
