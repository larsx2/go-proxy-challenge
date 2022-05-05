package v2

import (
  "log"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"

	"github.com/fly-hiring/platform-challenge/internal/target"
	"github.com/fly-hiring/platform-challenge/pkg/config"
)

func Keys(m map[int]string) []int {
  keys := make([]int, len(m))
  i := 0
  for v := range m {
    keys[i] = v
    i++
  }
  return keys
}

func GetConfigPorts(cfg config.Config) []int {
  ports := make([]int, 0)
  for _, app := range cfg.Apps {
    for _, port := range app.Ports {
      ports = append(ports, port)
    }
  }
  return ports
}

func GetDeletedPorts(oldPorts, newPorts []int) []int {
  newPortSet := make(map[int]bool)
  for _, v := range newPorts {
    newPortSet[v] = true
  }

  // Check if any element from the old set is missing
  // in the new set
  deletedPorts := make([]int, 0)
  for _, item := range oldPorts {
    if _, ok := newPortSet[item]; !ok {
      deletedPorts = append(deletedPorts, item)
    }
  }

  return deletedPorts
}

func getFd(ln *net.TCPListener) (int, error) {
  rawConn, err := ln.SyscallConn()
  if err != nil {
    return 0, err
  }

  fdC := make(chan int, 1)
  getFd := func(fd uintptr) {
    fdC <- int(fd)
  }

  if err := rawConn.Control(getFd); err != nil {
    return 0, err
  }
  fd := <-fdC

  return fd, nil
}

// getPortFromAddr returns the addr portion of the port as int
func getPortFromAddr(s string) int {
	tokens := strings.Split(s, ":")
	token, _ := strconv.Atoi(tokens[len(tokens)-1])
	return token

}

// tcpPipe is just a synchronized wrapper of io.Copy
func tcpPipe(in, out net.Conn, wg *sync.WaitGroup) {
	defer wg.Done()
	if _, err := io.Copy(out, in); err != nil {
		log.Printf("tcp-pipe: %q\n", err)
	}
}

// retryConnect find a valid dst from the target pool until `retries` attempts are made
func retryConnect(pool target.TargetPooler, retries int) (net.Conn, error) {
	dstAddr := pool.Get()

	retryAttempted := false
	for i := 0; i < retries; i++ {
		dst, err := net.Dial("tcp", dstAddr)
		if err != nil {
			badAddr := dstAddr
			dstAddr = pool.Get()
			log.Printf("[RECONNECT] '%s' is not up, let me try with '%s'", badAddr, dstAddr)
			retryAttempted = true
			continue
		}

		if retryAttempted {
			log.Printf("[SAVED CONNECT] '%s' worked!", dstAddr)
		} else {
			log.Printf("[CONNECTED] target=%s\n", dstAddr)
		}

		return dst, nil
	}
	return nil, fmt.Errorf("could not find a healthy target")
}

// handleConnection persists on finding a valid dst target and performs
// the connection forwarding src <-> dst
func handleConnection(src net.Conn, pool target.TargetPooler) {
	defer src.Close()

	retries := pool.Len()
	dst, err := retryConnect(pool, retries)
	if err != nil {
		log.Println(err)
		return
	}
	defer dst.Close()

	var wg sync.WaitGroup
	wg.Add(2)
	go tcpPipe(dst, src, &wg)
	go tcpPipe(src, dst, &wg)
	wg.Wait()
}
