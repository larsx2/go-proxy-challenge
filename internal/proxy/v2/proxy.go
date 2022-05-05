package v2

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
	Port          int
	ConfigStore   *config.ConfigStore
	ln            net.Listener
	cfg           config.Config
	appPortMap    map[int]string
  appTargetPool map[string]target.TargetPooler
  sockMap       *SockMap
  portMap       *PortMap
}

// NewProxy returns a new Proxy
func NewProxy(cfgStore *config.ConfigStore, port int) *Proxy {
	return &Proxy{
		Port: port,
		ConfigStore: cfgStore,

    appPortMap: make(map[int]string),
    appTargetPool: make(map[string]target.TargetPooler),

    sockMap: NewSockMap(SOCKET_MAP_PATH),
    portMap: NewPortMap(PORT_MAP_PATH),
	}
}

// ReloadConfig reads from the ConfigStore and update the BPF Port Map
func (p *Proxy) ReloadConfig() error {
	log.Println("[RELOAD] config...")

	cfg, err := p.ConfigStore.Read()
	if err != nil {
		return err
	}

  // get the old port set for cleaning up
  oldPorts := GetConfigPorts(p.cfg)
	p.cfg = cfg

  newPorts := make([]int, 0)
	for _, app := range p.cfg.Apps {
    p.appTargetPool[app.Name] = target.NewPool(app.Targets...)

    for _, port := range app.Ports {
      p.appPortMap[port] = app.Name

      if err := p.portMap.EnsureUpdate(port); err != nil {
        log.Printf("[BPF] failed to add port %d to port map\n", port)
      } else {
        log.Printf("[BPF] added listening port %d (%s)\n", port, app.Name)
      }

      newPorts = append(newPorts, port)
    }
	}

  deletedPorts := GetDeletedPorts(oldPorts, newPorts)
  for _, port := range deletedPorts {
    if err := p.portMap.Delete(port); err != nil {
      log.Printf("[BPF] failed to delete port %d from port map\n", port)
    }
  }

	return nil
}

// startListener spawns a listener and waits for connections
func (p *Proxy) startListener(ctx context.Context) {
	srcAddr := fmt.Sprintf(":%v", p.Port)
  addr, err := net.ResolveTCPAddr("tcp", srcAddr)
  if err != nil {
    log.Fatal(err)
  }

	ln, err := net.ListenTCP("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
  p.ln = ln
  
  if err := EnableSocketSteering(ln, p.sockMap); err != nil {
    log.Fatal(err)
  }

	log.Printf("new listener on port %d\n", p.Port)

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

    dstPort := getPortFromAddr(conn.LocalAddr().String())
    appName, ok := p.appPortMap[dstPort]
    if !ok {
      log.Printf("we are not currently accepting connection to port %d\n", dstPort)
      continue
    } 

    pool, ok := p.appTargetPool[appName]
    if !ok {
      log.Printf("port %d does not have valid target pool ", dstPort)
      delete(p.appPortMap, dstPort)
      continue
    }

    go handleConnection(conn, pool)
	}
}

func (p *Proxy) watchConfigChanges(ctx context.Context) {
	// watch for changes to the config
	cfgUpdates, err := p.ConfigStore.StartWatcher()
	if err != nil {
		log.Fatalln(err)
	}

	for cfg := range cfgUpdates {
		fmt.Println("got config change:", cfg)
		if err := p.ReloadConfig(); err != nil {
			log.Printf("there is something wrong with the config: %q", err)
		}
	}
}


// Start the proxy server
func (p *Proxy) Start(ctx context.Context) error {
  // Load BPF Maps
  if err := p.sockMap.Load(); err != nil {
    log.Fatal(err)
  }

  if err := p.portMap.Load(); err != nil {
    log.Fatal(err)
  }

  err := p.ReloadConfig()
  if err != nil {
    return err
  }
	// create a pool and start listening 
	go p.startListener(ctx)
	go p.watchConfigChanges(ctx)

	<-ctx.Done()
	return p.Stop()
}

// Stop closes all listeners
func (p *Proxy) Stop() error {
  CleanupPortMap(p.portMap, Keys(p.appPortMap))

  log.Println("[CLOSING] socket/port maps")
  p.sockMap.Close()
  p.portMap.Close()

  log.Println("[CLOSING] nsnet link")
  DisableNsNetLink()

	log.Printf("[CLOSING]listener on port %d\n", getPortFromAddr(p.ln.Addr().String()))
	return p.ln.Close()
}
