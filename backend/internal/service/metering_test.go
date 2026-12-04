package service

import (
	"fmt"
	"math"
	"sync"
	"testing"

	"ai-relay-platform/internal/model"
)

func TestLedger_ConcurrentIncrementalUsageNoLostUpdates(t *testing.T) {
	db, cfg := setupTestDB(t)
	authSvc := NewAuthService(db, cfg)
	ledgerSvc := NewLedgerService(db, authSvc)

	db.Create(&model.PlatformPricing{ResourceType: model.ResTypeOpenAIKey, DisplayName: "OpenAI", Category: "api_key", BaseBuyPrice: 4.0})
	user := model.User{Username: "u", PasswordHash: "x", Role: model.RoleSupplier, AncestorPath: "0/", InviteCode: "U1", Status: "active"}
	db.Create(&user)
	up := model.Upstream{Name: "Up", AdapterType: model.AdapterLocalProxy, Endpoint: "local://", Status: "active"}
	db.Create(&up)
	res := model.Resource{UserID: user.ID, ResourceType: model.ResTypeOpenAIKey, Category: "api_key", MaskedCredential: "x",
		FingerprintHash: "fp-conc", EncryptedPayload: "e", Status: model.ResStatusRunning, CurrentUpstreamID: &up.ID, MatchedUpPrice: 4.5}
	db.Create(&res)

	const n = 25
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, err := ledgerSvc.RecordIncrementalUsage(res.ID, fmt.Sprintf("k-%d", i), 0.2, TokenUsage{InputTokens: 10}); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent record error: %v", err)
	}

	// Replaying an idempotency key must not add usage again.
	if _, err := ledgerSvc.RecordIncrementalUsage(res.ID, "k-0", 0.2, TokenUsage{}); err != nil {
		t.Fatalf("replay error: %v", err)
	}

	var fresh model.Resource
	db.First(&fresh, res.ID)
	if math.Abs(fresh.TotalConsumedUSD-float64(n)*0.2) > 1e-6 {
		t.Fatalf("lost update: expected total %.2f, got %.6f", float64(n)*0.2, fresh.TotalConsumedUSD)
	}
	var count int64
	db.Model(&model.UsageRecord{}).Where("resource_id = ?", res.ID).Count(&count)
	if count != n {
		t.Fatalf("expected %d usage records, got %d", n, count)
	}
	// Chain integrity: every record's prev/curr must be contiguous.
	var recs []model.UsageRecord
	db.Where("resource_id = ?", res.ID).Order("curr_total_usd asc").Find(&recs)
	prev := 0.0
	for _, r := range recs {
		if math.Abs(r.PrevTotalUSD-prev) > 1e-6 {
			t.Fatalf("broken usage chain at record %d: prev=%.6f expected %.6f", r.ID, r.PrevTotalUSD, prev)
		}
		prev = r.CurrTotalUSD
	}
}

func TestLedger_SnapshotStaleCallerDoesNotDoubleCount(t *testing.T) {
	db, cfg := setupTestDB(t)
	ledgerSvc := NewLedgerService(db, NewAuthService(db, cfg))
	user := model.User{Username: "u2", PasswordHash: "x", Role: model.RoleSupplier, AncestorPath: "0/", InviteCode: "U2", Status: "active"}
	db.Create(&user)
	up := model.Upstream{Name: "Up2", AdapterType: model.AdapterMockHTTP, Endpoint: "x", Status: "active"}
	db.Create(&up)
	res := model.Resource{UserID: user.ID, ResourceType: model.ResTypeOpenAIKey, Category: "api_key", MaskedCredential: "x",
		FingerprintHash: "fp-snap", EncryptedPayload: "e", Status: model.ResStatusRunning, CurrentUpstreamID: &up.ID, MatchedUpPrice: 4}
	db.Create(&res)

	stale := res // caller still thinks total is 0
	if _, err := ledgerSvc.RecordUsageAndSplit(&res, "s1", 0, 10); err != nil {
		t.Fatal(err)
	}
	// A stale caller reporting the same cumulative 10 must produce no new delta.
	rec, err := ledgerSvc.RecordUsageAndSplit(&stale, "s2", 0, 10)
	if err != nil || rec != nil {
		t.Fatalf("expected no-op for stale snapshot, got rec=%v err=%v", rec, err)
	}
	rec, err = ledgerSvc.RecordUsageAndSplit(&stale, "s3", 0, 12.5)
	if err != nil || rec == nil || math.Abs(rec.DeltaUSD-2.5) > 1e-6 {
		t.Fatalf("expected delta 2.5, got rec=%+v err=%v", rec, err)
	}
}

func TestComputeReconcile(t *testing.T) {
	cases := []struct {
		local, reported float64
		alert           bool
	}{
		{100, 99, false},  // 1% gap, under 3%
		{100, 90, true},   // 10% gap
		{5, 4.8, false},   // gap 0.2 < 0.5 USD floor
		{0, 0, false},     // nothing yet
		{100, 120, false}, // upstream over-reports: not a loss for us
	}
	for _, c := range cases {
		r := ComputeReconcile(c.local, c.reported, 3, 0.5)
		if r.Alert != c.alert {
			t.Fatalf("local=%.2f reported=%.2f: expected alert=%v got %+v", c.local, c.reported, c.alert, r)
		}
	}
	if r := ComputeReconcile(100, 90, 3, 0.5); r.GapUSD != 10 || r.GapPct != 10 {
		t.Fatalf("unexpected gap: %+v", r)
	}
}
