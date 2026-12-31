package console

import (
	"encoding/json"
	"testing"
)

func sample(t *testing.T, id, payload string) SampleRecord {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(payload), &value); err != nil {
		t.Fatalf("payload: %v", err)
	}
	return SampleRecord{ExternalID: id, Payload: value}
}

// A path that names nothing is the failure this exists for: the source
// answers, the run succeeds, and the generated column is null in every row.
// Absent has to be told apart from null, because only one of them is a
// mistake in the configuration.
func TestProbeTellsAMisspelledPathFromAnEmptyOne(t *testing.T) {
	fields := []FieldRef{
		{Column: "doc_no", From: "docNo"},
		{Column: "doc_date", From: "docDate"},
		{Column: "amount", From: "totals.amount"},
		{Column: "customer", From: "custmer"},
		{Column: "source", Default: "acme"},
		{Column: "external_id", From: "$id"},
	}
	records := []SampleRecord{
		sample(t, "INV-1", `{"docNo":"INV-1","docDate":"2026-01-02","totals":{"amount":1500},"customer":"C01"}`),
		sample(t, "INV-2", `{"docNo":"INV-2","docDate":null,"totals":{"amount":0},"customer":"C02"}`),
	}

	byColumn := map[string]FieldProbe{}
	for _, probe := range ProbeFields(fields, records) {
		byColumn[probe.Column] = probe
	}

	if got := byColumn["doc_no"]; got.Present != 2 || got.Absent != 0 || got.Sample != "INV-1" {
		t.Errorf("doc_no %+v", got)
	}
	if got := byColumn["doc_date"]; got.Present != 1 || got.Null != 1 {
		t.Errorf("doc_date %+v, want one value and one null", got)
	}
	if got := byColumn["amount"]; got.Present != 2 {
		t.Errorf("amount %+v, want a nested path read", got)
	}
	// The one the operator is here to find.
	if got := byColumn["customer"]; got.Absent != 2 || got.Present != 0 {
		t.Errorf("customer %+v, want every record missing the path", got)
	}
	if got := byColumn["source"]; !got.Constant || got.Sample != "acme" {
		t.Errorf("source %+v, want the literal the generator writes", got)
	}
	// The identity is read from the stored key, which is the only way a
	// composite one can be read at all.
	if got := byColumn["external_id"]; got.Present != 2 || got.Sample != "INV-1" {
		t.Errorf("external_id %+v", got)
	}
}

// A zero is a value. Counting it as missing would send somebody looking for a
// mapping fault in a ledger line that is simply nil.
func TestProbeCountsZeroAndEmptyAsPresent(t *testing.T) {
	fields := []FieldRef{{Column: "amount", From: "amount"}, {Column: "note", From: "note"}}
	records := []SampleRecord{sample(t, "1", `{"amount":0,"note":""}`)}

	for _, probe := range ProbeFields(fields, records) {
		if probe.Present != 1 {
			t.Errorf("%s counted %+v, want one value", probe.Column, probe)
		}
	}
}

// The census answers the other half: what came back that nothing reads.
func TestKeysReportWhatTheRecordsCarry(t *testing.T) {
	fields := []FieldRef{{Column: "doc_no", From: "docNo"}}
	records := []SampleRecord{
		sample(t, "1", `{"docNo":"INV-1","status":"K","lines":[{"sku":"A"}],"totals":{"amount":1500}}`),
		sample(t, "2", `{"docNo":"INV-2","status":"P"}`),
	}

	byPath := map[string]PayloadKey{}
	for _, key := range Keys(fields, records) {
		byPath[key.Path] = key
	}

	if got := byPath["docNo"]; !got.Mapped || got.Count != 2 || got.Kind != "text" {
		t.Errorf("docNo %+v", got)
	}
	if got := byPath["status"]; got.Mapped || got.Count != 2 {
		t.Errorf("status %+v, want a path nothing reads", got)
	}
	// A path only one record carries is worth seeing as such: an optional
	// field and a renamed one look the same until the count is read.
	if got := byPath["totals.amount"]; got.Count != 1 || got.Kind != "number" {
		t.Errorf("totals.amount %+v", got)
	}
	if got := byPath["lines"]; got.Kind != "list" {
		t.Errorf("lines %+v, want a list left undescended", got)
	}
	if _, ok := byPath["lines.sku"]; ok {
		t.Errorf("the census descended into a list; lines are their own entity")
	}
}
