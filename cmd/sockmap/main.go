package main

import (
	"log"
	"os"
	"strconv"

	"github.com/cilium/ebpf"
	"github.com/oraoto/go-pidfd"
)

var (
	pid           = os.Getenv("PID")
	fd            = os.Getenv("FD")
	socketMapPath = os.Getenv("SOCKET_MAP_PATH")
)

func atoi(v string) int {
	i, err := strconv.Atoi(v)
	if err != nil {
		panic(err)
	}
	return i
}

func main() {
	pid = atoi(pid)
	fd = atoi(fd)

	pidFd, err := pidfd.Open(pid, 0)
	if err != nil {
		log.Fatal(err)
	}

	sockFd, err := pidFd.GetFd(fd, 0)
	if err != nil {
		log.Fatal(err)
	}

	socketMap, err := ebpf.LoadPinnedMap(socketMapPath, nil)
	if err != nil {
		log.Fatalln("load pinned map: ", err)
	}
	defer socketMap.Close()

	if err := socketMap.Update(int32(0), int64(sockFd), ebpf.UpdateAny); err != nil {
		log.Fataln("map update: ", err)
	}
}
