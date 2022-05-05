package target

import (
	"sync"
)

type TargetPooler interface {
  Get() string
  Update(targets ...string) Targets
  Len() int
}

type Targets []string

type Pool struct {
	mu      sync.Mutex
	counter int
	Targets Targets
}

func NewPool(targets ...string) *Pool {
	return &Pool{Targets: targets, counter: -1}
}

func (p *Pool) Get() string {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.counter = (p.counter + 1) % len(p.Targets)
	return p.Targets[p.counter]
}

func (p *Pool) Update(targets ...string) Targets {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.counter = -1
	p.Targets = targets
	return p.Targets
}

func (p *Pool) Len() int {
	p.mu.Lock()
	defer p.mu.Unlock()
  return len(p.Targets)
}
