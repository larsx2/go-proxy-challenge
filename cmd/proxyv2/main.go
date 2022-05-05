package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"

	proxy "github.com/fly-hiring/platform-challenge/internal/proxy/v2"
	"github.com/fly-hiring/platform-challenge/pkg/config"
)

func main() {
	ctx := newCancelableContext()
	cfgStore := config.NewConfigStore("./config.json")

	// TODO: put a proxy here :)
	proxyServer := proxy.NewProxy(cfgStore, proxy.PROXY_PORT)
	if err := proxyServer.Start(ctx); err != nil {
		fmt.Println("proxy start failed", err)
	}
	log.Println("server stopped.")
}

// newCancelableContext returns a context that gets canceled by a SIGINT
func newCancelableContext() context.Context {
	doneCh := make(chan os.Signal, 1)
	signal.Notify(doneCh, os.Interrupt)

	ctx := context.Background()
	ctx, cancel := context.WithCancel(ctx)

	go func() {
		<-doneCh
		log.Println("signal received")
		cancel()
	}()

	return ctx
}
