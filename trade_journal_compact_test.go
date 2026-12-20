package main

import (
	"path/filepath"
	"testing"
)

// Release red team (v0.83.1): a Settle written with writeSynced after compact() took its snapshot (compacting
// set) but before compactAsync held syncMu went to the old file and was not copied, so a restart before both
// players acknowledged lost the trade from the journal and answered trade_void.
func TestASettleWrittenAsCompactionStartsSurvivesIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trades.jsonl")
	j, _, _, err := openTradeJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	j.lines = tradeCompactAt
	if !j.needsCompact() {
		t.Fatal("expected the journal to be due for compaction")
	}
	x := &tradeRecord{Trade: "x1", At: 1, IDs: [2]int64{1, 2}}
	if err := j.writeSynced(tradeEntry{Settle: x}); err != nil {
		t.Fatal(err)
	}
	if err := j.compactAsync(nil, nil); err != nil {
		t.Fatal(err)
	}
	_, pending, settles, err := openTradeJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = pending
	found := false
	for _, r := range settles {
		if r.Trade == "x1" {
			found = true
		}
	}
	if !found {
		t.Fatal("the settling trade vanished from the journal across compaction")
	}
}
