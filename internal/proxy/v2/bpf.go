package v2

import (
  "log"
	"github.com/cilium/ebpf"
  "github.com/cilium/ebpf/link"
	"github.com/oraoto/go-pidfd"
  "net"
  "fmt"
  "os"
)

func LoadPinnedMap(path string) (*ebpf.Map, error) {
  bpfMap, err := ebpf.LoadPinnedMap(path, nil)
  if err != nil {
    return nil, err
  }

  return bpfMap, nil
}

func DisableNsNetLink() error {
  lnk, err := link.LoadPinnedLink(NS_LINK_PATH, nil)
  if err != nil {
    return err
  }
  if err := lnk.Unpin(); err != nil {
    return err
  }

  return lnk.Close()
}

func EnableSocketSteering(ln *net.TCPListener, sockMap *SockMap) error {
  prog, err := ebpf.LoadPinnedProgram(PINNED_PROGRAM_PATH, nil)
  if err != nil {
    return fmt.Errorf("loading pinned program: %q", err)
  }
  defer prog.Close()

  fd, err := getFd(ln)
  if err != nil {
    return err
  }

  pidFd, err := pidfd.Open(os.Getpid(), 0)
  if err != nil {
    return err
  }

  sockFd, err := pidFd.GetFd(fd, 0)
  if err != nil {
    return err
  }

  if err := sockMap.Load(); err != nil {
    return fmt.Errorf("sockmap load: %q", err)
  }

  if err := sockMap.EnsureUpdate(sockFd); err != nil {
    return fmt.Errorf("sockmap update: %q", err)
  }

  return SkAttach(prog, NS_LINK_PATH)
}

func SkAttach(prog *ebpf.Program, linkPath string) error {
  // Get an FD for this process network namespace (netns)
  netns, err := os.Open("/proc/self/ns/net")
  if err != nil {
    return fmt.Errorf("open netns: %q", err)
  }
  defer netns.Close()

  // Attach BPF sk_lookup program to the (netns) with a BPF link
  lnk, err := link.AttachNetNs(int(netns.Fd()), prog)
  if err != nil {
    return fmt.Errorf("attach netns: %q", err)
  }
  defer lnk.Close()

  // Pin the BPF link (otherwise would be destroyed on FD close)
  if err := lnk.Pin(linkPath); err != nil {
    return fmt.Errorf("pin link: %q", err)
  }

  return nil
}

func CleanupPortMap(portMap *PortMap, ports []int) {
  for _, port := range ports {
    if err := portMap.Delete(port); err != nil {
      log.Printf("[WARN] failed to remove port %d from %s", port, PORT_MAP_PATH)
    }
  }
}

