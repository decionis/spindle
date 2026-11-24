package domain

import (
	"slices"
	"testing"
	"time"
)

func art(id string, at int, refs ...string) Article {
	return Article{ID: id, Subject: id, Author: "a-" + id, Time: time.Unix(int64(at), 0), References: refs}
}

func TestThreadsGiveEachReplyItsParentAndKeepTimeOrder(t *testing.T) {
	t.Parallel()
	list := []Article{art("<r2>", 3, "<r>", "<r1>"), art("<r3>", 4, "<r>", "<r1>", "<r2>"), art("<r1>", 2, "<r>"), art("<r>", 1)}
	threads := Threads(list)
	if len(threads) != 1 {
		t.Fatalf("threads = %d; want 1", len(threads))
	}
	var order, parents []string
	for _, r := range threads[0].Replies {
		order = append(order, r.ID)
		parents = append(parents, r.Parent)
	}
	if !slices.Equal(order, []string{"<r1>", "<r2>", "<r3>"}) || !slices.Equal(parents, []string{"<r>", "<r1>", "<r2>"}) {
		t.Fatalf("order %v parents %v", order, parents)
	}
	if threads[0].Root.Parent != "" {
		t.Fatal("a root has no parent")
	}
}

func TestThreadsAttachAnOrphanReplyToTheRoot(t *testing.T) {
	t.Parallel()
	threads := Threads([]Article{art("<r>", 1), art("<late>", 5, "<r>", "<gone>")})
	if len(threads) != 1 || len(threads[0].Replies) != 1 || threads[0].Replies[0].Parent != "<r>" {
		t.Fatalf("orphan not attached to the root: %+v", threads)
	}
	if got := threads[0].Replies[0].References; !slices.Equal(got, []string{"<r>", "<gone>"}) {
		t.Fatalf("References were rewritten: %v", got)
	}
}

func TestReplyReferencesBoundKeepsRootAndNewestParents(t *testing.T) {
	t.Parallel()
	refs := []string{"<root>"}
	for i := 0; i < 30; i++ {
		parent := Article{ID: "<p" + string(rune('a'+i%26)) + string(rune('a'+i/26)) + ">", References: refs}
		refs = ReplyReferences(parent)
		if len(refs) > MaxReferences || refs[0] != "<root>" || refs[len(refs)-1] != parent.ID {
			t.Fatalf("step %d: %v", i, refs)
		}
	}
	if len(refs) != MaxReferences {
		t.Fatalf("len = %d", len(refs))
	}
}
