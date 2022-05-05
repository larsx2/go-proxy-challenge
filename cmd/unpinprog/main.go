package main

import (
        "log"
        "github.com/cilium/ebpf"
)

const (
	PinnedProgramPath = "/sys/fs/bpf/proxy_dispatch_prog"
)

func main() {
        prog, err := ebpf.LoadPinnedProgram(PinnedProgramPath, nil)
        if err != nil {
                log.Fatal("loading pinned program: ", err)
        }
        defer prog.Close()

	if err := prog.Unpin(); err != nil {
		log.Printf("unpinning: %q", err)
	}
	log.Printf("%q", prog)
}
