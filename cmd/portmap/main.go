package main

import (
	"os"
	"strconv"
        "log"
        "github.com/cilium/ebpf"
)

var (
        portMapPath = os.Getenv("PORT_MAP_PATH")
	port        = os.Getenv("PORT")
)

func main() {
        portMap, err := ebpf.LoadPinnedMap(portMapPath, nil)
        if err != nil {
                log.Println("load pinned map")
                log.Fatal(err)
        }

	port, err := strconv.Atoi(port)
	if err != nil {
		panic(err)
	}

        if err := portMap.Update(uint16(port), uint8(0), ebpf.UpdateAny); err != nil {
                log.Fatal("map update: ", err)
        }

        portMap.Close()
	fmt.Printf("bpf map %s updated with port %s
}
