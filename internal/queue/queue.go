// Package queue holds waiting requests for the static baselines.
// A single owner goroutine must serialize all operations.
package queue

import "container/list"

type Queue struct {
	limit   int
	waiting list.List
	index   map[uint64]*list.Element
}

func New(limit int) *Queue {
	if limit < 1 {
		panic("waiting limit must be positive")
	}
	return &Queue{limit: limit, index: make(map[uint64]*list.Element)}
}

func (q *Queue) Len() int { return q.waiting.Len() }

// Offer reserves a waiting slot. IDs must be unique across a run.
func (q *Queue) Offer(id uint64) bool {
	if q.Len() >= q.limit || q.index[id] != nil {
		return false
	}
	q.index[id] = q.waiting.PushBack(id)
	return true
}

// Cancel returns false if the ID has already left the queue.
func (q *Queue) Cancel(id uint64) bool {
	e := q.index[id]
	if e == nil {
		return false
	}
	q.waiting.Remove(e)
	delete(q.index, id)
	return true
}

func (q *Queue) Pop() (uint64, bool) {
	e := q.waiting.Front()
	if e == nil {
		return 0, false
	}
	id := e.Value.(uint64)
	q.Cancel(id)
	return id, true
}
