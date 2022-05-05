package v2

import (
  "github.com/cilium/ebpf"
)

type PortMap struct {
  Path   string
  bpfMap *ebpf.Map 
}

func NewPortMap(pinnedPath string) *PortMap {
  return &PortMap{Path: pinnedPath}
}

func (s *PortMap) Load() error {
  bpfMap, err := LoadPinnedMap(s.Path)
  if err != nil {
    return err
  }
  s.bpfMap = bpfMap
  return nil
}

func (s *PortMap) Close() error {
  return s.bpfMap.Close()
}

func (s *PortMap) EnsureUpdate(port int) error {
  return s.bpfMap.Update(uint16(port), uint8(0), ebpf.UpdateAny)
}

func (p *PortMap) Lookup(port int) error {
  var value string
  return p.bpfMap.Lookup(uint16(port), &value)
}

func (p *PortMap) Delete(port int) error {
  return p.bpfMap.Delete(uint16(port))
}
