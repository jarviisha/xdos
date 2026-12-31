package auth

import (
	"context"
	"testing"
)

// The log answers two questions: what happened here lately, and what has this
// one kind of thing been doing — which is how a run of refused sign-ins is
// found among a day of ordinary work.
func TestTheLogReadsBackNewestFirstAndByKind(t *testing.T) {
	audit := &Audit{Pool: testPool(t)}
	ctx := context.Background()

	audit.Record(ctx, Event{Actor: "root", Action: ActionSignIn, Address: "10.0.0.1", Detail: "scope *"})
	audit.Record(ctx, Event{Action: ActionSignInRefused, Target: "root", Address: "10.0.0.2"})
	audit.Record(ctx, Event{Actor: "root", Action: ActionSecretWrite, Target: "ACME_API_KEY"})

	events, err := audit.Recent(ctx, 10, 0, "")
	if err != nil {
		t.Fatalf("Recent: %v", err)
	}
	if len(events) != 3 {
		t.Fatalf("read %d events", len(events))
	}
	if events[0].Action != ActionSecretWrite || events[2].Action != ActionSignIn {
		t.Errorf("not newest first: %+v", events)
	}
	if events[0].Target != "ACME_API_KEY" || events[0].Actor != "root" {
		t.Errorf("event %+v", events[0])
	}

	refused, err := audit.Recent(ctx, 10, 0, ActionSignInRefused)
	if err != nil {
		t.Fatalf("Recent: %v", err)
	}
	if len(refused) != 1 || refused[0].Target != "root" || refused[0].Address != "10.0.0.2" {
		t.Fatalf("refused %+v", refused)
	}
	// A refused sign-in has no actor: nobody proved who they were.
	if refused[0].Actor != "" {
		t.Errorf("a refused sign-in names an actor: %+v", refused[0])
	}

	// The page continues from the oldest it holds.
	next, err := audit.Recent(ctx, 10, events[1].ID, "")
	if err != nil {
		t.Fatalf("Recent: %v", err)
	}
	if len(next) != 1 || next[0].ID != events[2].ID {
		t.Fatalf("next page %+v", next)
	}
}

// Recording is not allowed to decide whether the thing it records happens, so
// a store with nowhere to write says nothing and returns.
func TestRecordingWithNoStoreIsSilent(t *testing.T) {
	var audit *Audit
	audit.Record(context.Background(), Event{Action: ActionSignIn})
	(&Audit{}).Record(context.Background(), Event{Action: ActionSignIn})
}
