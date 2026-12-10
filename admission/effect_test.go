package admission

import "testing"

// TestEffectSetContainsAll pins the single admission primitive: a required set
// may be checked against a granted∩provided set in one call.
func TestEffectSetContainsAll(t *testing.T) {
	granted := NewEffectSet(EffectRead, EffectWrite)
	if !granted.ContainsAll(NewEffectSet(EffectRead)) {
		t.Fatal("read ⊆ {read,write} must hold")
	}
	if !granted.ContainsAll(NewEffectSet(EffectRead, EffectWrite)) {
		t.Fatal("self ⊆ self must hold")
	}
	if granted.ContainsAll(NewEffectSet(EffectExec)) {
		t.Fatal("exec ⊄ {read,write}")
	}
	if granted.ContainsAll(NewEffectSet(EffectRead, EffectExec)) {
		t.Fatal("partial overlap must not satisfy containment")
	}
	if !granted.ContainsAll(0) {
		t.Fatal("the empty required set is always contained")
	}
}

// TestEffectSetIntersect proves the granted∩provided step.
func TestEffectSetIntersect(t *testing.T) {
	got := NewEffectSet(EffectRead, EffectWrite).Intersect(NewEffectSet(EffectWrite, EffectExec))
	want := NewEffectSet(EffectWrite)
	if got != want {
		t.Fatalf("intersect = %v, want %v", got, want)
	}
}

// TestEffectSetEffectsIsCanonicalOrder: enumeration is deterministic, so
// policy data and audit output never drift with map iteration.
func TestEffectSetEffectsIsCanonicalOrder(t *testing.T) {
	got := NewEffectSet(EffectUserData, EffectRead, EffectExec).Effects()
	want := []Effect{EffectRead, EffectExec, EffectUserData}
	if len(got) != len(want) {
		t.Fatalf("effects = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("effects = %v, want %v", got, want)
		}
	}
}

// TestEffectSetStringIsStable names the set the same way Effect.String names
// one member.
func TestEffectSetStringIsStable(t *testing.T) {
	if s := NewEffectSet(EffectRead, EffectWrite).String(); s != "read|write" {
		t.Fatalf("String() = %q, want %q", s, "read|write")
	}
	if s := EffectSet(0).String(); s != "none" {
		t.Fatalf("empty String() = %q, want %q", s, "none")
	}
}

// TestAllEffectsCoversEveryDeclaredEffect guards the allow-all default against
// a newly added Effect being silently omitted.
func TestAllEffectsCoversEveryDeclaredEffect(t *testing.T) {
	for _, e := range []Effect{EffectRead, EffectWrite, EffectExec, EffectNetwork, EffectUserData, EffectEvolve} {
		if !AllEffects().Has(e) {
			t.Fatalf("AllEffects() must contain %s", e)
		}
	}
}

// TestEffectEvolveIsADistinctNamedClass pins the E4 decision: rewriting the
// run's own capability set is its own policy-relevant effect, not a re-use of
// write/exec. It must have its own bit, its own canonical name, and round-trip
// through ParseEffect.
func TestEffectEvolveIsADistinctNamedClass(t *testing.T) {
	if got := EffectEvolve.String(); got != "evolve" {
		t.Fatalf("EffectEvolve.String() = %q, want %q", got, "evolve")
	}
	if EffectEvolve&(EffectRead|EffectWrite|EffectExec|EffectNetwork|EffectUserData) != 0 {
		t.Fatal("EffectEvolve must occupy its own bit, distinct from every other effect")
	}
	if e, ok := ParseEffect("evolve"); !ok || e != EffectEvolve {
		t.Fatalf("ParseEffect(\"evolve\") = (%v, %v), want (%v, true)", e, ok, EffectEvolve)
	}
	if !AllEffects().Has(EffectEvolve) {
		t.Fatal("AllEffects() must contain evolve (D5: all means every declared effect)")
	}
}
