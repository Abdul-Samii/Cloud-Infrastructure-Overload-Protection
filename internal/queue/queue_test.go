package queue

import "testing"

func TestReleaseOnce(t *testing.T) {
	q := New(3)
	if !q.Offer(0) || q.Offer(0) || !q.Offer(1) || !q.Offer(2) || q.Offer(3) {
		t.Fatal("reservation")
	}
	if !q.Cancel(1) || q.Cancel(1) || q.Len() != 2 || !q.Offer(3) || q.Offer(4) {
		t.Fatal("slot accounting")
	}
	for _, want := range []uint64{0, 2, 3} {
		id, ok := q.Pop()
		if !ok || id != want || q.Cancel(id) {
			t.Fatalf("expected %d, got %d (present %v)", want, id, ok)
		}
	}
	if _, ok := q.Pop(); ok || q.Len() != 0 {
		t.Fatal("expected empty queue")
	}
}

func TestBurst(t *testing.T) {
	for _, limit := range []int{1, 4, 8, 16, 32, 64, 128} {
		q := New(limit)
		for i := 0; i < 10000; i++ {
			if q.Offer(uint64(i)) != (i < limit) || q.Len() > limit {
				t.Fatalf("limit %d, arrival %d", limit, i)
			}
		}
	}
}
