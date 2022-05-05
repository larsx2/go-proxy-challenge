package proxy

import (
	"strings"
	"strconv"
	"sync"
	"fmt"
	"io"
	"log"
	"net"
	"github.com/fly-hiring/platform-challenge/internal/target"
)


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
func retryConnect(pool *target.Pool, retries int) (net.Conn, error) {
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
func handleConnection(src net.Conn, pool *target.Pool) {
	defer src.Close()

	retries := len(pool.Targets)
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

