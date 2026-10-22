// Package agents provides a bounded planner/worker/verifier protocol.
// It intentionally has no free-form agent-to-agent messaging.
package agents

import (
	"errors"
	"sync"
)

// Role is a bounded agent role.
type Role string

const (
	Planner  Role = "planner"
	Worker   Role = "worker"
	Verifier Role = "verifier"
)

// Task is one bounded unit of work.
type Task struct {
	ID        string `json:"id"`
	Role      Role   `json:"role"`
	Input     string `json:"input"`
	DependsOn string `json:"depends_on,omitempty"`
	Status    string `json:"status"`
	Result    string `json:"result,omitempty"`
}

// Coordinator tracks a small DAG of tasks with explicit state transitions.
type Coordinator struct {
	mu    sync.Mutex
	tasks map[string]*Task
	order []string
}

// New creates an empty task coordinator.
func New() *Coordinator {
	return &Coordinator{tasks: make(map[string]*Task)}
}

// Submit adds a task. Dependencies must already exist.
func (c *Coordinator) Submit(t Task) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if t.ID == "" {
		return errors.New("task id is required")
	}
	if _, exists := c.tasks[t.ID]; exists {
		return errors.New("duplicate task id")
	}
	if t.Role != Planner && t.Role != Worker && t.Role != Verifier {
		return errors.New("invalid role")
	}
	if t.DependsOn != "" {
		if _, ok := c.tasks[t.DependsOn]; !ok {
			return errors.New("dependency does not exist")
		}
	}
	t.Status = "pending"
	c.tasks[t.ID] = &t
	c.order = append(c.order, t.ID)
	return nil
}

// Claim returns the oldest runnable task for a role.
func (c *Coordinator) Claim(role Role) (Task, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, id := range c.order {
		t := c.tasks[id]
		if t.Role != role || t.Status != "pending" {
			continue
		}
		if t.DependsOn != "" && c.tasks[t.DependsOn].Status != "done" {
			continue
		}
		t.Status = "running"
		return *t, true
	}
	return Task{}, false
}

// Complete completes one task and returns its result.
func (c *Coordinator) Complete(id, result string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.tasks[id]
	if t == nil {
		return errors.New("task not found")
	}
	if t.Status != "running" {
		return errors.New("task is not running")
	}
	t.Status = "done"
	t.Result = result
	return nil
}

// Snapshot returns a copy of tasks in submission order.
func (c *Coordinator) Snapshot() []Task {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Task, 0, len(c.order))
	for _, id := range c.order {
		out = append(out, *c.tasks[id])
	}
	return out
}
