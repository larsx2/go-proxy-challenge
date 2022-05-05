package v2

const (
  PROXY_PORT          = 8080
  PINNED_PROGRAM_PATH = "/sys/fs/bpf/proxy_dispatch_prog"
  SOCKET_MAP_PATH     = "/sys/fs/bpf/proxy_socket"
  PORT_MAP_PATH       = "/sys/fs/bpf/proxy_ports"
  NS_LINK_PATH        = "/sys/fs/bpf/proxy_dispatch_link"
)
