package handler

import "testing"

func TestPickFreeArticleIDRange(t *testing.T) {
	seen := map[uint]bool{}
	for i := 0; i < 500; i++ {
		id, err := pickFreeArticleID(func(uint) (bool, error) { return false, nil })
		if err != nil {
			t.Fatal(err)
		}
		if id < articleIDMin || id > articleIDMax {
			t.Fatalf("id %d out of range [%d,%d]", id, articleIDMin, articleIDMax)
		}
		seen[id] = true
	}
	if len(seen) < 480 {
		t.Fatalf("too few unique ids: %d/500", len(seen))
	}
}

func TestPickFreeArticleIDRetriesOnTaken(t *testing.T) {
	calls := 0
	id, err := pickFreeArticleID(func(uint) (bool, error) {
		calls++
		return calls < 3, nil // 前两次当作已占用
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("expected 3 attempts, got %d", calls)
	}
	if id < articleIDMin {
		t.Fatalf("bad id %d", id)
	}
}

func TestPickFreeArticleIDGivesUp(t *testing.T) {
	if _, err := pickFreeArticleID(func(uint) (bool, error) { return true, nil }); err == nil {
		t.Fatal("expected error when all ids taken")
	}
}
