package measurement

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGetMeasurementsWithClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "testuser" || pass != "testpass" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		w.Write([]byte(`
			var webdata_now_p = "1234.5";
			var webdata_today_e = "42.3";
			var webdata_total_e = "9999.9";
		`))
	}))
	defer server.Close()

	client := &http.Client{}
	result, err := GetMeasurementsWithClient(client, server.URL, "testuser", "testpass")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result[KeyPowerNow] != 1234.5 {
		t.Errorf("power = %v, want 1234.5", result[KeyPowerNow])
	}
	if result[KeyEnergyToday] != 42.3 {
		t.Errorf("energy today = %v, want 42.3", result[KeyEnergyToday])
	}
	if result[KeyEnergyTotal] != 9999.9 {
		t.Errorf("energy total = %v, want 9999.9", result[KeyEnergyTotal])
	}
}

func TestGetMeasurementsWithClient_Unauthorized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	client := &http.Client{}
	_, err := GetMeasurementsWithClient(client, server.URL, "wrong", "creds")

	if err == nil {
		t.Fatal("expected error for unauthorized, got nil")
	}
}

func TestExtractValue(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		wantErr bool
	}{
		{"valid", `var webdata_now_p = "123.4";`, false},
		{"not found", `some other data`, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := extractValue(tt.data, rePowerNow)
			if (err != nil) != tt.wantErr {
				t.Errorf("extractValue() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
