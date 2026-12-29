package worker

import "testing"

func TestDelegationsIsolateDispatchesAndAllowOneClaim(t *testing.T) {
	store := NewDelegationStore()
	pending := store.Stage(10, "pending")
	rejected := store.Stage(10, "rejected")
	store.Discard(10, rejected)
	if _, ok := store.take(10, rejected); ok {
		t.Fatal("rejected dispatch retained its delegation")
	}
	if _, ok := store.take(11, pending); ok {
		t.Fatal("another run claimed the pending delegation")
	}
	if got, ok := store.take(10, pending); !ok || got != "pending" {
		t.Fatal("pending dispatch lost its delegation when another dispatch was rejected")
	}
	if _, ok := store.take(10, pending); ok {
		t.Fatal("pending delegation could be claimed twice")
	}
}

func TestDelegationsCancelAndExpireUnclaimedAuthority(t *testing.T) {
	store := NewDelegationStore()
	canceled := store.Stage(10, "canceled")
	other := store.Stage(11, "other")
	store.CancelRun(10)
	if _, ok := store.take(10, canceled); ok {
		t.Fatal("canceled run retained a claimable delegation")
	}
	if got, ok := store.take(11, other); !ok || got != "other" {
		t.Fatal("cancel removed another run's delegation")
	}

	expired := store.stage(10, "expired", 0)
	if _, ok := store.take(10, expired); ok {
		t.Fatal("expired delegation was still claimable")
	}
}
