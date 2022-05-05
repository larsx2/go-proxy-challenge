package v2

import (
  "github.com/cilium/ebpf"
)

type SockMap struct {
  Path string
  bpfMap *ebpf.Map
}

func NewSockMap(pinnedPath string) *SockMap {
  return &SockMap{Path: pinnedPath}
}

func (s *SockMap) Load() error {
  bpfMap, err := LoadPinnedMap(s.Path)
  if err != nil {
    return err
  }
  s.bpfMap = bpfMap
  return nil
}

func (s *SockMap) Close() error {
  return s.bpfMap.Close()
}

func (s *SockMap) EnsureUpdate(sockFd int) error {
	return s.bpfMap.Update(uint32(0), uint64(sockFd), ebpf.UpdateAny)
}

func (s *SockMap) Lookup(key int, sockFd *uint64) error {
  return s.bpfMap.Lookup(uint32(key), sockFd)
}

func (s *SockMap) Delete(port int) error {
  return s.bpfMap.Delete(uint32(port))
}
