package auth

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The actions recorded. Named here rather than written at each call site, so
// that the page that reads them can list what it might find and two spellings
// of one thing cannot drift apart.
const (
	ActionSignIn        = "sign-in"
	ActionSignInRefused = "sign-in.refused"
	ActionSignInLocked  = "sign-in.locked"
	ActionClaim         = "deployment.claim"
	ActionAccountWrite  = "account.write"
	ActionAccountRemove = "account.remove"
	ActionSecretWrite   = "secret.write"
	ActionSecretRemove  = "secret.remove"
	ActionConfigSave    = "config.save"
	ActionConfigExport  = "config.export"
	ActionRuleSave      = "rule.save"
	ActionModelSave     = "model.save"
	ActionModelRemove   = "model.remove"
	ActionRunRequest    = "run.request"
	ActionBuildRequest  = "build.request"
	ActionSettingsSave  = "settings.save"
)

// Actions is every action this build records, in the order a page offers
// them. Read by the console so that the filter it draws cannot list a kind
// that is never written, or miss one that is.
var Actions = []string{
	ActionSignIn, ActionSignInRefused, ActionSignInLocked, ActionClaim,
	ActionAccountWrite, ActionAccountRemove,
	ActionSecretWrite, ActionSecretRemove,
	ActionConfigSave, ActionConfigExport, ActionRuleSave, ActionModelSave, ActionModelRemove, ActionSettingsSave,
	ActionRunRequest, ActionBuildRequest,
}

// Event is one thing done to this deployment.
type Event struct {
	ID int64     `json:"id"`
	At time.Time `json:"at"`
	// Actor is the account that did it, empty for something attempted
	// without a session.
	Actor  string `json:"actor"`
	Action string `json:"action"`
	// Target is what it was about: the account written, the secret's name,
	// the rule saved. Never a value.
	Target  string `json:"target,omitempty"`
	Detail  string `json:"detail,omitempty"`
	Address string `json:"address,omitempty"`
}

// Audit is the record of what was done to this deployment.
type Audit struct {
	Pool *pgxpool.Pool
}

// Record writes one event.
//
// It is called after the thing it records has happened, and its failure does
// not undo that: a deployment whose log cannot be written is a deployment
// with a problem, not one that should stop letting people sign in. The
// failure is logged where the operator's own log collector will see it.
func (a *Audit) Record(ctx context.Context, event Event) {
	if a == nil || a.Pool == nil {
		return
	}
	// The request that caused this may be over — a refused sign-in returns
	// before this lands — so the write gets a context of its own rather than
	// being cancelled halfway.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()

	if _, err := a.Pool.Exec(ctx,
		`insert into auth.audit_log (actor, action, target, detail, address)
		 values ($1, $2, $3, $4, $5)`,
		event.Actor, event.Action, event.Target, event.Detail, event.Address); err != nil {
		slog.Error("recording an event", "action", event.Action, "error", err)
	}
}

// Recent reads the log newest first. before is the id to continue from,
// zero for the newest page; action narrows it to one kind, empty for all.
func (a *Audit) Recent(ctx context.Context, limit int, before int64, action string) ([]Event, error) {
	rows, err := a.Pool.Query(ctx,
		`select id, at, actor, action, target, detail, address
		   from auth.audit_log
		  where ($1 = 0 or id < $1)
		    and ($2 = '' or action = $2)
		  order by id desc
		  limit $3`, before, action, limit)
	if err != nil {
		return nil, fmt.Errorf("read the log: %w", err)
	}
	return collectEvents(rows)
}

func collectEvents(rows pgx.Rows) ([]Event, error) {
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.ID, &e.At, &e.Actor, &e.Action, &e.Target, &e.Detail, &e.Address); err != nil {
			return nil, fmt.Errorf("read an event: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read an event: %w", err)
	}
	return out, nil
}
