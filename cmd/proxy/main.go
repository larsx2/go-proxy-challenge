package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"

	"github.com/fly-hiring/platform-challenge/internal/proxy"
	"github.com/fly-hiring/platform-challenge/pkg/config"
)

func main() {
	ctx := newCancelableContext()

	cfgStore := config.NewConfigStore("./config.json")

	// watch for changes to the config
	ch, err := cfgStore.StartWatcher()
	if err != nil {
		log.Fatalln(err)
	}
	defer cfgStore.Close()

	// TODO: put a proxy here :)
	proxyServer := proxy.NewProxy(cfgStore)
	err = proxyServer.ReloadConfig()
	if err != nil {
		log.Fatalln(err)
	}

	go func() {
		for cfg := range ch {
			fmt.Println("got config change:", cfg)
			if err := proxyServer.ReloadConfig(); err != nil {
				log.Printf("there is something wrong with the config: %q", err)
			}
		}
	}()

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
