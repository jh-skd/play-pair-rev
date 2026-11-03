package app

import (
	"strings"
	"testing"
	"time"
)

func configEnv(t *testing.T) {
	t.Helper()
	for name, value := range map[string]string{
		"DATABASE_URL":     "postgres://localhost/play-pair",
		"DEEPSEEK_API_KEY": "test-key", "PLANNING_TIMEOUT": "2m",
		"HTTP_ADDR": ":8080", "STARTUP_TIMEOUT": "5s", "READY_TIMEOUT": "1s", "SHUTDOWN_TIMEOUT": "10s",
		"AMAP_API_KEY": "",
	} {
		t.Setenv(name, value)
	}
}

func TestLoadConfig(t *testing.T) {
	configEnv(t)
	t.Setenv("HTTP_ADDR", "127.0.0.1:9090")
	t.Setenv("READY_TIMEOUT", "250ms")
	t.Setenv("AMAP_API_KEY", "amap-key")
	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.httpAddr != "127.0.0.1:9090" ||
		cfg.readyTimeout != 250*time.Millisecond ||
		cfg.amapKey != "amap-key" {
		t.Fatalf("unexpected configuration: %#v", cfg)
	}
}

func TestLoadConfigRejectsInvalidSettings(t *testing.T) {
	for _, test := range []struct{ name, value string }{
		{"DATABASE_URL", ""}, {"HTTP_ADDR", "localhost"}, {"HTTP_ADDR", ":0"},
		{"HTTP_ADDR", ":65536"}, {"HTTP_ADDR", ":http"}, {"HTTP_ADDR", ""},
		{"STARTUP_TIMEOUT", "0s"}, {"READY_TIMEOUT", "-1s"}, {"SHUTDOWN_TIMEOUT", "bad"},
		{"DEEPSEEK_API_KEY", ""}, {"PLANNING_TIMEOUT", "6m"}, {"PLANNING_TIMEOUT", "0s"},
	} {
		t.Run(test.name+"="+test.value, func(t *testing.T) {
			configEnv(t)
			t.Setenv(test.name, test.value)
			_, err := loadConfig()
			if err == nil || !strings.Contains(err.Error(), test.name) {
				t.Fatalf("error = %v; want error naming %s", err, test.name)
			}
		})
	}
}

func TestDurationEnv(t *testing.T) {
	if got, err := durationEnv("PLAY_PAIR_TEST_UNSET_DURATION", 3*time.Second); err != nil || got != 3*time.Second {
		t.Fatalf("default duration = %v, %v", got, err)
	}
	t.Setenv("MIGRATION_TIMEOUT", "")
	if _, err := durationEnv("MIGRATION_TIMEOUT", time.Minute); err == nil {
		t.Fatal("empty duration must be rejected")
	}
}

func TestTrustedProxyCIDRsAreValidated(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/play-pair")
	t.Setenv("DEEPSEEK_API_KEY", "test-key")
	t.Setenv("TRUSTED_PROXY_CIDRS", "127.0.0.1/32, invalid")
	if _, err := loadConfig(); err == nil {
		t.Fatal("invalid trusted proxy accepted")
	}
	t.Setenv("TRUSTED_PROXY_CIDRS", "127.0.0.1/32,10.0.0.0/8")
	cfg, err := loadConfig()
	if err != nil || len(cfg.trustedProxies) != 2 {
		t.Fatalf("proxies=%v err=%v", cfg.trustedProxies, err)
	}
}
