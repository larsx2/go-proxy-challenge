package proxy

import (
	"context"
	"fmt"
	"log"
	"net"

	"github.com/fly-hiring/platform-challenge/internal/target"
	"github.com/fly-hiring/platform-challenge/pkg/config"
)

// Proxy stores the state of the server
type Proxy struct {
	ConfigStore *config.ConfigStore
	cfg         config.Config
	listeners   map[string][]net.Listener
}

// NewProxy returns a new Proxy
func NewProxy(cfg *config.ConfigStore) *Proxy {
	return &Proxy{
		ConfigStore: cfg,
		listeners:   make(map[string][]net.Listener),
	}
}

func (p *Proxy) ReloadConfig() error {
	log.Println("reading config again")
	cfg, err := p.ConfigStore.Read()
	if err != nil {
		return err
	}
	p.cfg = cfg

	p.updateListeners()
	return nil
}

// updateListeners
func (p *Proxy) updateListeners() {
	fmt.Println("update", p.cfg)
}

// addListener extends the slice of listeners grouped by app
func (p *Proxy) addListener(appName string, ln net.Listener) {
	p.listeners[appName] = append(p.listeners[appName], ln)
}

// startAppListener spawns a listener and waits for connections
func (p *Proxy) startAppListener(ctx context.Context, name string, port int, pool *target.Pool) {
	srcAddr := fmt.Sprintf(":%v", port)
	ln, err := net.Listen("tcp", srcAddr)
	if err != nil {
		log.Fatal(err)
	}

	log.Printf("new listener on port %d app(%s)", port, name)
	p.addListener(name, ln)

	for {
		conn, err := ln.Accept()
		if err != nil {
			if oerror, ok := err.(*net.OpError); ok {
				// XXX: This gets triggered on ln.Close() most likely because of io.Copy
				if oerror.Err.Error() == "use of closed network connection" {
					return
				}
			}
			log.Println(err)
			return
		}

		go handleConnection(conn, pool)
	}
}

// Start spawns each listener port associated with an app
func (p *Proxy) Start(ctx context.Context) error {
	for _, app := range p.cfg.Apps {

		pool := target.NewPool(app.Targets...)

		for _, port := range app.Ports {
			go p.startAppListener(ctx, app.Name, port, pool)
		}
	}

	<-ctx.Done()
	p.Stop()

	return nil
}

// Stop closes all listeners
func (p *Proxy) Stop() error {
	for app, listeners := range p.listeners {
		for _, ln := range listeners {
			log.Printf("closing app(%s) listener on port %d\n", app, getPortFromAddr(ln.Addr().String()))
			ln.Close()
		}
	}
	return nil
}
