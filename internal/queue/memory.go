package queue

import (
	"context"
	"sync"
)

type Memory struct {
	h  Handler
	wg sync.WaitGroup
}

func NewMemory(h Handler) *Memory {
	return &Memory{h: h}
}

func (m *Memory) Enqueue(_ context.Context, t Task) error {
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.h(context.Background(), t)
	}()
	return nil
}

func (m *Memory) Wait() {
	m.wg.Wait()
}
