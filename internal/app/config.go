package app

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

type config struct {
	httpAddr        string
	databaseURL     string
	startupTimeout  time.Duration
	readyTimeout    time.Duration
	shutdownTimeout time.Duration
	planningTimeout time.Duration
	deepseekKey     string
	amapKey         string
	pexelsKey       string
	pixabayKey      string
	trustedProxies  []string
}

func loadConfig() (config, error) {
	cfg := config{httpAddr: ":8080", databaseURL: os.Getenv("DATABASE_URL")}
	if cfg.databaseURL == "" {
		return config{}, errors.New("DATABASE_URL is required")
	}
	cfg.deepseekKey = os.Getenv("DEEPSEEK_API_KEY")
	cfg.amapKey = os.Getenv("AMAP_API_KEY")
	cfg.pexelsKey = os.Getenv("PEXELS_API_KEY")
	cfg.pixabayKey = os.Getenv("PIXABAY_API_KEY")
	if cfg.deepseekKey == "" {
		return config{}, errors.New("DEEPSEEK_API_KEY is required")
	}
	if value := os.Getenv("TRUSTED_PROXY_CIDRS"); value != "" {
		for _, item := range strings.Split(value, ",") {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			if _, _, err := net.ParseCIDR(item); err != nil {
				return config{}, errors.New("TRUSTED_PROXY_CIDRS must contain valid CIDRs")
			}
			cfg.trustedProxies = append(cfg.trustedProxies, item)
		}
	}
	if value, set := os.LookupEnv("HTTP_ADDR"); set {
		cfg.httpAddr = value
	}
	_, port, err := net.SplitHostPort(cfg.httpAddr)
	if err != nil {
		return config{}, errors.New("HTTP_ADDR must be host:port")
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return config{}, errors.New("HTTP_ADDR must contain a port between 1 and 65535")
	}
	for _, setting := range []struct {
		name     string
		fallback time.Duration
		target   *time.Duration
	}{
		{"STARTUP_TIMEOUT", 5 * time.Second, &cfg.startupTimeout},
		{"READY_TIMEOUT", time.Second, &cfg.readyTimeout},
		{"SHUTDOWN_TIMEOUT", 10 * time.Second, &cfg.shutdownTimeout},
		{"PLANNING_TIMEOUT", 2 * time.Minute, &cfg.planningTimeout},
	} {
		*setting.target, err = durationEnv(setting.name, setting.fallback)
		if err != nil {
			return config{}, err
		}
	}
	if cfg.planningTimeout > 5*time.Minute {
		return config{}, errors.New("PLANNING_TIMEOUT must not exceed 5m")
	}
	return cfg, nil
}

func durationEnv(name string, fallback time.Duration) (time.Duration, error) {
	value, set := os.LookupEnv(name)
	if !set {
		return fallback, nil
	}
	duration, err := time.ParseDuration(value)
	if err != nil || duration <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration", name)
	}
	return duration, nil
}
