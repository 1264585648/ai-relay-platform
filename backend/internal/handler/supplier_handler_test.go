package handler

import (
	"strings"
	"testing"

	"ai-relay-platform/internal/model"
)

func TestClassifyHeat(t *testing.T) {
	cases := []struct {
		demand, remaining int
		want              string
	}{
		{100, 80, HeatHot},
		{100, 60, HeatHot},
		{100, 59, HeatNormal},
		{100, 15, HeatNormal},
		{100, 14, HeatNearlyFull},
		{100, 0, HeatPaused},
		{0, 0, HeatPaused},
	}
	for _, c := range cases {
		if got := ClassifyHeat(c.demand, c.remaining); got != c.want {
			t.Fatalf("ClassifyHeat(%d,%d)=%s want %s", c.demand, c.remaining, got, c.want)
		}
	}
}

func TestSanitizeResourceForSupplier(t *testing.T) {
	upID := uint(3)
	r := model.Resource{
		Status: model.ResStatusRunning, VirtualKey: "sk-relay-x", UpstreamName: "LK999", UpstreamChannelID: "9001",
		CurrentUpstreamID: &upID, MatchedUpPrice: 5.7, SyncMode: "proxy", UpstreamReportedUSD: 9, ReconcileAlert: true,
		StatusMessage: "已比价分发至 LK999 (85% 折扣)", TotalConsumedUSD: 10, TotalEarnedCNY: 45,
	}
	SanitizeResourceForSupplier(&r)
	if r.VirtualKey != "" || r.UpstreamName != "" || r.UpstreamChannelID != "" || r.CurrentUpstreamID != nil ||
		r.MatchedUpPrice != 0 || r.SyncMode != "" || r.UpstreamReportedUSD != 0 || r.ReconcileAlert {
		t.Fatalf("sensitive fields not cleared: %+v", r)
	}
	if strings.Contains(r.StatusMessage, "LK999") || r.StatusMessage != FriendlyStatus(model.ResStatusRunning) {
		t.Fatalf("status message not sanitized: %q", r.StatusMessage)
	}
	if r.TotalConsumedUSD != 10 || r.TotalEarnedCNY != 45 {
		t.Fatal("supplier's own figures must be preserved")
	}
}
