package gpu

import (
	"testing"
)

// проверяем загрузчик без GPU
func TestLoaderQueue(t *testing.T) {
	l := &Loader{
		sem:     make(chan struct{}, 2),
		queue:   make(chan loadResult, 8),
		pending: make(map[string]bool),
	}
	for i := 0; i < 4; i++ {
		name := string(rune('a' + i))
		l.Go(name, func() (LoadFunc, error) {
			return func(_ *Device) (any, error) { return name + "_done", nil }, nil
		})
	}
	out := l.Wait()
	if len(out) != 4 {
		t.Fatalf("Wait returned %d, want 4", len(out))
	}
	if l.Pending() != 0 {
		t.Fatalf("pending = %d, want 0", l.Pending())
	}
}

// Wait ждёт задачи и вызывает LoadFunc
func TestLoaderWait(t *testing.T) {
	l := &Loader{
		sem:     make(chan struct{}, 2),
		queue:   make(chan loadResult, 8),
		pending: make(map[string]bool),
	}
	for i := 0; i < 3; i++ {
		name := string(rune('a' + i))
		l.Go(name, func() (LoadFunc, error) {
			return func(_ *Device) (any, error) { return name, nil }, nil
		})
	}
	out := l.Wait()
	if len(out) != 3 {
		t.Fatalf("Wait returned %d, want 3", len(out))
	}
	if l.Pending() != 0 {
		t.Fatalf("pending = %d, want 0", l.Pending())
	}
}

func TestLoaderDedup(t *testing.T) {
	l := &Loader{
		sem:     make(chan struct{}, 1),
		queue:   make(chan loadResult, 8),
		pending: make(map[string]bool),
	}
	l.Go("x", func() (LoadFunc, error) { return nil, nil })
	l.Go("x", func() (LoadFunc, error) { return nil, nil })
	if l.Pending() != 1 {
		t.Fatalf("pending = %d, want 1 (dup ignored)", l.Pending())
	}
}
