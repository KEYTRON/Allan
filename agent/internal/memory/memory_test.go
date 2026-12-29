package memory

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestUnclosedSessionsAndPrefixResume(t *testing.T) {
	ctx := context.Background()
	mem, err := Open(filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer mem.Close()

	// Session 1: never called EndSession (simulates crash / closed terminal)
	s1 := "11111111-aaaa-bbbb-cccc-000000000001"
	if err := mem.StartSession(ctx, &Session{ID: s1, StartedAt: time.Now(), Backend: "ollama", Model: "m1"}); err != nil {
		t.Fatal(err)
	}
	if err := mem.AppendMessage(ctx, s1, "user", "привет"); err != nil {
		t.Fatal(err)
	}
	if err := mem.AppendMessage(ctx, s1, "assistant", "здравствуй"); err != nil {
		t.Fatal(err)
	}

	// Session 2: empty session (should NOT shadow s1 in LastSessionID / SessionIDs)
	s2 := "22222222-aaaa-bbbb-cccc-000000000002"
	if err := mem.StartSession(ctx, &Session{ID: s2, StartedAt: time.Now().Add(time.Second), Backend: "ollama", Model: "m1"}); err != nil {
		t.Fatal(err)
	}

	last, err := mem.LastSessionID(ctx)
	if err != nil {
		t.Fatalf("LastSessionID: %v", err)
	}
	if last != s1 {
		t.Fatalf("LastSessionID = %q, want %q", last, s1)
	}

	list, err := mem.SessionIDs(ctx, 10)
	if err != nil {
		t.Fatalf("SessionIDs: %v", err)
	}
	if len(list) != 1 || list[0].MessageCount != 2 {
		t.Fatalf("SessionIDs = %+v, want 1 session with MessageCount=2", list)
	}

	resolved, err := mem.ResolveSessionID(ctx, "11111111")
	if err != nil || resolved != s1 {
		t.Fatalf("ResolveSessionID(prefix) = %q, %v", resolved, err)
	}

	if err := mem.DeleteSessionIfEmpty(ctx, s2); err != nil {
		t.Fatal(err)
	}
	if _, err := mem.ResolveSessionID(ctx, "22222222"); err == nil {
		t.Fatalf("expected empty session s2 to be deleted")
	}
}

func TestFactsAddSearchDelete(t *testing.T) {
	ctx := context.Background()
	mem, err := Open(filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer mem.Close()

	if err := mem.AddFact(ctx, "s1", "Проект Allan написан на Go и использует Bubbletea"); err != nil {
		t.Fatal(err)
	}
	if err := mem.AddFact(ctx, "s1", "Прод-сервер живёт на Gentoo OpenRC"); err != nil {
		t.Fatal(err)
	}

	// Query with punctuation/quotes that previously tripped raw FTS5 MATCH
	hits, err := mem.SearchFacts(ctx, `на чём написан "Allan"? (Go!)`, 5)
	if err != nil {
		t.Fatalf("SearchFacts: %v", err)
	}
	if len(hits) == 0 {
		t.Fatalf("expected at least 1 hit from SearchFacts")
	}

	facts, err := mem.ListFacts(ctx, 10)
	if err != nil || len(facts) != 2 {
		t.Fatalf("ListFacts = %+v, %v", facts, err)
	}
	if err := mem.DeleteFact(ctx, facts[0].ID); err != nil {
		t.Fatalf("DeleteFact: %v", err)
	}
	if mem.FactCount(ctx) != 1 {
		t.Fatalf("FactCount = %d, want 1", mem.FactCount(ctx))
	}
}
