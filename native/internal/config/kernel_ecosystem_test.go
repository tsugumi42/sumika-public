package config

import "testing"

func TestWebDisabledAndQuotaValidation(t *testing.T) {
	w, err := ParseWeb([]byte("magpie:\n  baseUrl: http://127.0.0.1:3425/v1\nweb:\n  enabled: false\n"))
	if err != nil {
		t.Fatal(err)
	}
	if w.Enabled || w.MonthlyMicroCredits != nil {
		t.Fatal("默认开启或自给消费额度")
	}
	for _, raw := range []string{"web:\n  monthlyMicroCredits: 1.5\n", "web:\n  dailySearch: -1\n", "web:\n  maxInflight: 9\n", "web:\n  responseMaxBytes: 5242881\n"} {
		if _, err := ParseWeb([]byte(raw)); err == nil {
			t.Fatalf("配置未拒绝 %q", raw)
		}
	}
}
