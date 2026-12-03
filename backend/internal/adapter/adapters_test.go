package adapter

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ai-relay-platform/internal/model"
)

func TestLK999Adapter_CloudIAMAndMetrics(t *testing.T) {
	var captured map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/openapi/accounts":
			_ = json.NewDecoder(r.Body).Decode(&captured)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 9001, "status": "active", "msg": "ok"})
		case "/api/v1/openapi/metrics/query":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"accounts": []map[string]any{
					{"account_id": "9001", "total_cost": 12.34, "status": "banned", "message": "key revoked"},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	adp := NewLK999Adapter()
	up := &model.Upstream{Endpoint: srv.URL}

	res, err := adp.PushResource(context.Background(), up, "lk-key", PushRequest{
		ResourceID:       7,
		ResourceType:     model.ResTypeVertexADC,
		CredentialToPush: `{"region":"us-central1","adc_config":{"project_id":"proj-123"}}`,
		TPM:              200000,
		RPM:              120,
		DiscountPct:      55,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.ChannelID != "9001" {
		t.Fatalf("expected channel 9001, got %s", res.ChannelID)
	}
	if captured["provider"] != "google" || captured["region"] != "us-central1" {
		t.Fatalf("unexpected vertex payload: %#v", captured)
	}

	snap, err := adp.PullUsage(context.Background(), up, "lk-key", "9001")
	if err != nil {
		t.Fatalf("pull usage error: %v", err)
	}
	if snap.Status != model.ResStatusBanned || snap.TotalConsumedUSD != 12.34 {
		t.Fatalf("unexpected snapshot: %#v", snap)
	}
}

func TestG1SupplierAdapter_FileKiroAndDiagnose(t *testing.T) {
	var sawMultipart bool
	var sawDiagnose bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/supplier/import/files":
			sawMultipart = strings.Contains(r.Header.Get("Content-Type"), "multipart/form-data")
			_ = json.NewEncoder(w).Encode(map[string]any{"account_id": "g1_acc_1", "message": "imported"})
		case r.URL.Path == "/api/supplier/import/refresh-tokens":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if _, ok := body["ksk_tokens"]; !ok {
				t.Fatalf("expected ksk_tokens in body, got %#v", body)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"account_id": "g1_kiro_2"})
		case r.URL.Path == "/api/supplier/accounts/g1_kiro_2/diagnose":
			sawDiagnose = true
			_ = json.NewEncoder(w).Encode(map[string]any{"healthy": true, "message": "ok"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	adp := NewG1SupplierAdapter()
	up := &model.Upstream{Endpoint: srv.URL}

	// File upload path
	res1, err := adp.PushResource(context.Background(), up, "yfp_token", PushRequest{
		ResourceID:         1,
		ResourceType:       model.ResTypeGoogleAGRT,
		CredentialToPush:   `{"refresh_token":"1//0gdemo"}`,
		CredentialFileName: "antigravity-1.json",
	})
	if err != nil || !sawMultipart || res1.ChannelID != "g1_acc_1" {
		t.Fatalf("file import failed: err=%v multipart=%v res=%#v", err, sawMultipart, res1)
	}

	// Kiro ksk_ + diagnose path
	res2, err := adp.PushResource(context.Background(), up, "yfp_token", PushRequest{
		ResourceID:       2,
		ResourceType:     model.ResTypeKiroAccount,
		CredentialToPush: "ksk_test_123456|us-east-1",
	})
	if err != nil || !sawDiagnose || res2.ChannelID != "g1_kiro_2" {
		t.Fatalf("kiro push failed: err=%v diag=%v res=%#v", err, sawDiagnose, res2)
	}
}

func TestStarcalc004Adapter_RejectSocksAndSessionPush(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/starcalc/auth/login":
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "star-jwt-123", "expires_in": 3600})
		case "/api/onboard/slots":
			_ = json.NewEncoder(w).Encode(map[string]any{"ready": 2, "custom": 100, "total": 102})
		case "/api/onboard/sk":
			_ = json.NewEncoder(w).Encode(map[string]any{"account_id": "004_ch_88", "message": "ok"})
		case "/api/accounts/tree-settlements":
			_ = json.NewEncoder(w).Encode(map[string]any{"account_id": "004_ch_88", "total_consumed_usd": 45.5, "status": "running"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	adp := NewStarcalc004Adapter()
	up := &model.Upstream{Endpoint: srv.URL}
	cred := `{"email":"test@qq.com","password":"secret"}`

	// Reject SOCKS5
	if _, err := adp.PushResource(context.Background(), up, cred, PushRequest{
		ResourceID:       1,
		CredentialToPush: "sk-ant-sid01-abc",
		ProxyURL:         "socks5://1.2.3.4:1080",
	}); err == nil {
		t.Fatal("expected socks5 rejection")
	}

	res, err := adp.PushResource(context.Background(), up, cred, PushRequest{
		ResourceID:       1,
		CredentialToPush: "sk-ant-sid01-abc",
		ProxyURL:         "http://1.2.3.4:8080",
	})
	if err != nil || res.ChannelID != "004_ch_88" {
		t.Fatalf("push failed: err=%v res=%#v", err, res)
	}

	snap, err := adp.PullUsage(context.Background(), up, cred, "004_ch_88")
	if err != nil || snap.TotalConsumedUSD != 45.5 {
		t.Fatalf("pull usage failed: err=%v snap=%#v", err, snap)
	}
}

func TestNewAPIAdapter_PullUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": map[string]any{
				"used_quota": 2500000.0, // $5.00 USD (500k per USD)
				"enabled":    true,
			},
		})
	}))
	defer srv.Close()

	adp := NewNewAPIAdapter()
	snap, err := adp.PullUsage(context.Background(), &model.Upstream{Endpoint: srv.URL}, "adm-key", "12")
	if err != nil {
		t.Fatalf("newapi pull error: %v", err)
	}
	if snap.TotalConsumedUSD != 5.0 || snap.Status != model.ResStatusRunning {
		t.Fatalf("unexpected newapi snapshot: %#v", snap)
	}
}
