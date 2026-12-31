package workerpool

import (
	"sync"
	"sync/atomic"
)

type Task func() error

type WorkerPool struct {
	tasks       chan Task
	errors      []error
	errorsMutex sync.Mutex
	wg          sync.WaitGroup
	completed   atomic.Int64
}

func NewWorkerPool(size int) *WorkerPool {
	p := &WorkerPool{
		tasks: make(chan Task, size),
	}

	for range size {
		go p.worker()
	}

	return p
}

func (p *WorkerPool) AddTask(task Task) {
	p.wg.Add(1)

	p.tasks <- task
}

func (p *WorkerPool) CloseAndWait() []error {
	close(p.tasks)
	p.wg.Wait()

	return p.errors
}

// Completed returns the number of tasks that finished without error.
// Read it after CloseAndWait.
func (p *WorkerPool) Completed() int64 {
	return p.completed.Load()
}

func (p *WorkerPool) worker() {
	for task := range p.tasks {
		err := task()
		if err != nil {
			p.errorsMutex.Lock()
			p.errors = append(p.errors, err)
			p.errorsMutex.Unlock()
		} else {
			p.completed.Add(1)
		}

		p.wg.Done()
	}
}
