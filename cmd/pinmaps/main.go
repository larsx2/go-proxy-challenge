package main

import (
        "log"
        "github.com/cilium/ebpf"
)

const (
	PinnedProgramPath = "/sys/fs/bpf/proxy_dispatch_prog"
	PinnedRootPath = "/sys/fs/bpf/"
)

func main() {
        prog, err := ebpf.LoadPinnedProgram(PinnedProgramPath, nil)
        if err != nil {
                log.Fatal("loading pinned program: ", err)
        }
        defer prog.Close()

	info, err := prog.Info()
	if err != nil {
		panic(err)
	}
	mapIDs, ok := info.MapIDs()
	if !ok {
		panic("no maps associated to this program")
	}

	for _, mapID := range mapIDs {
		bpfMap, err :=  ebpf.NewMapFromID(mapID)
		if err != nil {
			panic(err)
		}
		if !bpfMap.IsPinned() {
			info, err := bpfMap.Info()
			if err != nil {
				panic(err)
			}

			log.Printf("Name=%s, ID=%d\n", info.Name, mapID)
			if err := bpfMap.Pin(PinnedRootPath + info.Name); err != nil {
				log.Fatalf("failed to pin %s (%d)\n", info.Name, mapID)
			}
		}
	}
}
