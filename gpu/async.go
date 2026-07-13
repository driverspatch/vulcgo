// SPDX-License-Identifier: MIT
//
// vulcgo - Vulkan rendering library for Go
//
// project:  vulcgo
// homepage: https://project-fe.dev
// author:   c0redev <https://unitdev.run>
// license:  MIT (see LICENSE)
//
// async.go - асинхронная загрузка ресурсов

package gpu

import (
	"fmt"
	"sync"
)

// LoadFunc создаёт ресурс из cpu данных в основном потоке
type LoadFunc func(dev *Device) (any, error)

type loadTask struct {
	name string
	// prepare готовит CPU-данные в горутине (IO/парсинг), чтобы не блокировать кадр
	prepare func() (LoadFunc, error)
}

type loadResult struct {
	name string
	val  any
	err  error
}

// Loader готовит ресурсы в фоне и отдаёт их через Poll или Wait
type Loader struct {
	dev     *Device
	sem     chan struct{}
	queue   chan loadResult
	mu      sync.Mutex
	pending map[string]bool
	wg      sync.WaitGroup
}

// NewLoader создаёт загрузчик. workers задаёт число горутин
func NewLoader(dev *Device, workers int) *Loader {
	if workers < 1 {
		workers = 4
	}
	l := &Loader{
		dev:     dev,
		sem:     make(chan struct{}, workers),
		queue:   make(chan loadResult, 64),
		pending: make(map[string]bool),
	}
	return l
}

// go запускает асинхронную подготовку ресурса name. prepare выполняется в
// горутине (IO/парсинг), результат передаётся в LoadFunc, который выполняется
// в основном потоке при Poll/Wait (создание GPU-буферов)
func (l *Loader) Go(name string, prepare func() (LoadFunc, error)) {
	l.mu.Lock()
	if l.pending[name] {
		l.mu.Unlock()
		return
	}
	l.pending[name] = true
	l.mu.Unlock()

	l.wg.Add(1)
	go func() {
		defer l.wg.Done()
		l.sem <- struct{}{}
		defer func() { <-l.sem }()
		fn, err := prepare()
		if err != nil {
			l.queue <- loadResult{name: name, err: err}
			return
		}
		l.queue <- loadResult{name: name, val: fn}
	}()
}

// poll неблокирующе возвращает один готовый ресурс. Для val типа LoadFunc
// вызывает его в основном потоке и возвращает (any, error). Если очередь
// пуста, возвращает (nil, nil, false)
func (l *Loader) Poll() (name string, val any, err error, ok bool) {
	select {
	case r := <-l.queue:
		l.mu.Lock()
		delete(l.pending, r.name)
		l.mu.Unlock()
		if r.err != nil {
			return r.name, nil, r.err, true
		}
		if fn, is := r.val.(LoadFunc); is {
			v, e := fn(l.dev)
			return r.name, v, e, true
		}
		return r.name, r.val, nil, true
	default:
		return "", nil, nil, false
	}
}

// wait блокируется до завершения всех задач, вызывая LoadFunc в основном
// потоке. Возвращает карту name->(val, err)
func (l *Loader) Wait() map[string]any {
	out := make(map[string]any)
	l.wg.Wait()
	close(l.queue)
	for r := range l.queue {
		l.mu.Lock()
		delete(l.pending, r.name)
		l.mu.Unlock()
		if r.err != nil {
			out[r.name] = fmt.Errorf("async load %q: %w", r.name, r.err)
			continue
		}
		if fn, is := r.val.(LoadFunc); is {
			v, e := fn(l.dev)
			if e != nil {
				out[r.name] = e
			} else {
				out[r.name] = v
			}
			continue
		}
		out[r.name] = r.val
	}
	return out
}

// Pending возвращает число ещё не готовых задач
func (l *Loader) Pending() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.pending)
}
