package main

import (
        "os"
        "log"
        "github.com/cilium/ebpf"
        "github.com/cilium/ebpf/link"
)

func main() {
        // 1. Open the pinned BPF program
        prog, err := ebpf.LoadPinnedProgram("/sys/fs/bpf/echo_dispatch_prog", nil)
        if err != nil {
                log.Fatal("loading pinned program: ", err)
        }
        defer prog.Close()

        // 2. Get an FD for this process network namespace (netns)
        netns, err := os.Open("/proc/self/ns/net")
        if err != nil {
                log.Fatal("open netns: ", err)
        }
        defer netns.Close()

        // 3. Attach BPF sk_lookup program to the (netns) with a BPF link
        lnk, err := link.AttachNetNs(int(netns.Fd()), prog)
        if err != nil {
                log.Fatal("attach netns: ", err)
        }
        defer lnk.Close()

        // 4. Pin the BPF link (otherwise would be destroyed on FD close)
        // attr.pathname = uint64(link_path)
        // attr.bpf_fd = link_fd
        // attr.file_flags = 0
        if err := lnk.Pin("/sys/fs/bpf/echo_dispatch_link"); err != nil {
                log.Fatal("pin link: ", err)
        }
}
