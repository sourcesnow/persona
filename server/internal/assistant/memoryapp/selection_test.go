package memoryapp

import (
	"github.com/nwverse/persona/server/internal/assistant/sceneuse"
	"github.com/nwverse/persona/server/internal/proto"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func budgetEntries(prefix string, n, size int) []proto.AssistantEntry {
	var out []proto.AssistantEntry
	for i := range n {
		out = append(out, proto.AssistantEntry{ID: proto.AssistantEntryID(prefix + strconv.Itoa(i)), Text: "qa alpha beta " + strings.Repeat("q", size-len("qa alpha beta "))})
	}
	return out
}

func budgetIDs(prefix string, from, to int) []string {
	var out []string
	for i := from; i < to; i++ {
		out = append(out, prefix+strconv.Itoa(i))
	}
	return out
}

var standingMain = NewAssembly(Scene{}, RoleStanding, "").WithSource("", true, nil, false)

func knownGeneral(proto.AssistantEntry) sceneuse.InfoUse { return sceneuse.InfoUse{Known: true} }
func testUsage(info sceneuse.InfoUse, sc sceneuse.Scene) sceneuse.UsageRule {
	return sceneuse.BaseUsage(info, sc, nil)
}

type selectionTestResult struct {
	Entries   []proto.AssistantEntry
	Sensitive []string
}

func selectTestEntries(entries []proto.AssistantEntry, f Assembly, info func(proto.AssistantEntry) sceneuse.InfoUse) selectionTestResult {
	entries, sensitive := SelectEntries(entries, f, info, testUsage)
	return selectionTestResult{entries, sensitive}
}
func TestMemoryStandingBudgetsApart(t *testing.T) {
	ext := budgetEntries(ExtensionEntryIDPrefix+"qa-", 8, 500) // 4000 bytes: all fit the extension's 4096
	ledger := budgetEntries("entry-qa-", 3, 600)               // 1800 bytes: the newest two fit the ledger's 1536
	// The assembler's order (memorySources): the extension's, then the ledger's, so the ledger's are spent first.
	a := selectTestEntries(append(slices.Clone(ext), ledger...), standingMain, knownGeneral)
	want := append(budgetIDs(ExtensionEntryIDPrefix+"qa-", 0, 8), budgetIDs("entry-qa-", 1, 3)...)
	if got := EntryIDs(a.Entries); !slices.Equal(got, want) {
		t.Errorf("standing = %v, want %v", got, want)
	}
	// The other way round: the extension's spent first leave the ledger's budget whole.
	a = selectTestEntries(append(slices.Clone(ledger), ext...), standingMain, knownGeneral)
	want = append(budgetIDs("entry-qa-", 1, 3), budgetIDs(ExtensionEntryIDPrefix+"qa-", 0, 8)...)
	if got := EntryIDs(a.Entries); !slices.Equal(got, want) {
		t.Errorf("standing, the ledger's oldest = %v, want %v", got, want)
	}
	// An extension entry from elsewhere (personal, general) spends the same extension budget, not the ledger's personal one.
	elsewhere := func(e proto.AssistantEntry) sceneuse.InfoUse {
		if strings.HasPrefix(string(e.ID), ExtensionEntryIDPrefix) {
			return sceneuse.InfoUse{Known: true, SourceTrack: "qa-plain"}
		}
		return sceneuse.InfoUse{Known: true}
	}
	extElsewhere := budgetEntries(ExtensionEntryIDPrefix+"qa-", 8, 500)
	for i := range extElsewhere {
		extElsewhere[i].Scope.Personal = true
	}
	a = selectTestEntries(append(extElsewhere, ledger...), standingMain, elsewhere)
	want = append(budgetIDs(ExtensionEntryIDPrefix+"qa-", 0, 8), budgetIDs("entry-qa-", 1, 3)...)
	if got := EntryIDs(a.Entries); !slices.Equal(got, want) {
		t.Errorf("standing, the extension's from elsewhere = %v, want %v", got, want)
	}
}

// Past the budget, newest/most important first; an entry that does not fit leaves room for a smaller older one.
func TestMemoryExtensionStandingOverBudget(t *testing.T) {
	small := proto.AssistantEntry{ID: proto.AssistantEntryID(ExtensionEntryIDPrefix + "qa-small"), Text: strings.Repeat("s", 90)}
	entries := append([]proto.AssistantEntry{small}, budgetEntries(ExtensionEntryIDPrefix+"qa-", 10, 500)...)
	a := selectTestEntries(entries, standingMain, knownGeneral)
	// Newest first: qa-9 … qa-2 take 4000 bytes, qa-1 and qa-0 do not fit the 96 left, qa-small does.
	want := append([]string{string(small.ID)}, budgetIDs(ExtensionEntryIDPrefix+"qa-", 2, 10)...)
	if got := EntryIDs(a.Entries); !slices.Equal(got, want) {
		t.Errorf("over the default budget = %v, want %v", got, want)
	}
}

// A stated budget holds up to 4096; none or 0 uses the owner default (4096).

// With applicability off, entries without a triple keep the old "any" scope; on filters a known role mismatch and replaces "any" with the actual role only on triple-carrying entries.
func TestMemoryApplicabilityAssembly(t *testing.T) {
	who := func(role string) *proto.AssistantEntryWho {
		return &proto.AssistantEntryWho{Mode: proto.AssistantEntryApplicabilityLimited, Executors: []string{role}}
	}
	entry := func(id string, w *proto.AssistantEntryWho) proto.AssistantEntry {
		return proto.AssistantEntry{ID: proto.AssistantEntryID("memory-extension:" + id), Text: "qa " + id,
			Scope: proto.AssistantEntryScope{Executor: "any", Personal: true}, Who: w}
	}
	entries := []proto.AssistantEntry{entry("qa-leader", who("leader")), entry("qa-plain", nil), entry("qa-worker", who("worker"))}
	off := selectTestEntries(entries, standingMain, knownGeneral)
	if got := strings.Join(EntryIDs(off.Entries), ","); got != "memory-extension:qa-leader,memory-extension:qa-plain,memory-extension:qa-worker" {
		t.Fatalf("off ids = %s", got)
	}
	if off.Entries[0].Scope.Executor != "any" {
		t.Fatalf("off executor = %q", off.Entries[0].Scope.Executor)
	}
	f := standingMain
	f.memoryCheck, f.memoryRole = true, "worker"
	on := selectTestEntries(entries, f, knownGeneral)
	if got := strings.Join(EntryIDs(on.Entries), ","); got != "memory-extension:qa-plain,memory-extension:qa-worker" {
		t.Fatalf("on ids = %s", got)
	}
	for _, e := range on.Entries {
		want := "any"
		if strings.HasSuffix(string(e.ID), "qa-worker") {
			want = "worker"
		}
		if e.Scope.Executor != want {
			t.Errorf("%s executor = %q, want %q", e.ID, e.Scope.Executor, want)
		}
	}
}

func TestMemoryHandOffBudgetsApart(t *testing.T) {
	ext := budgetEntries(ExtensionEntryIDPrefix+"qa-", 3, 600)
	ledger := budgetEntries("entry-qa-", 3, 600)
	f := NewAssembly(Scene{}, RoleHandOff, "qa alpha beta")
	a := selectTestEntries(append(ext, ledger...), f, knownGeneral)
	want := append(budgetIDs(ExtensionEntryIDPrefix+"qa-", 1, 3), budgetIDs("entry-qa-", 1, 3)...)
	if got := EntryIDs(a.Entries); !slices.Equal(got, want) {
		t.Errorf("hand-off = %v, want %v", got, want)
	}
}
