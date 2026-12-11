package metrics

import (
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestDefaultMetricsConfig(t *testing.T) {
	defaults := DefaultConfig()

	zhtest.AssertEqual(t, "/metrics", defaults.Endpoint)
	zhtest.AssertNotNil(t, defaults.ServerAddr)
	zhtest.AssertEqual(t, "localhost:9090", *defaults.ServerAddr)

	expectedDurationBuckets := []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}
	zhtest.AssertEqual(t, expectedDurationBuckets, defaults.DurationBuckets)

	expectedSizeBuckets := []float64{100, 1000, 10000, 100000, 1000000, 10000000}
	zhtest.AssertEqual(t, expectedSizeBuckets, defaults.SizeBuckets)

	zhtest.AssertEqual(t, 0, len(defaults.ExcludedPaths))

	zhtest.AssertNotNil(t, defaults.PathLabelFunc)
	result := defaults.PathLabelFunc("/api/users/123")
	zhtest.AssertEqual(t, "/api/users/123", result)

	zhtest.AssertNil(t, defaults.CustomLabels)
	zhtest.AssertEqual(t, 0, len(defaults.IncludedPaths))
	zhtest.AssertNil(t, defaults.Registry)
}

func TestDefaultMetricsConfig_ReturnsIndependentCopies(t *testing.T) {
	first := DefaultConfig()
	second := DefaultConfig()

	first.DurationBuckets[0] = 99
	first.SizeBuckets[0] = 99
	first.ExcludedPaths = append(first.ExcludedPaths, "/health")
	*first.ServerAddr = "localhost:9999"

	if second.DurationBuckets[0] != 0.005 {
		t.Fatalf("second default duration bucket = %v, want 0.005", second.DurationBuckets[0])
	}
	if second.SizeBuckets[0] != 100 {
		t.Fatalf("second default size bucket = %v, want 100", second.SizeBuckets[0])
	}
	if len(second.ExcludedPaths) != 0 {
		t.Fatalf("second default excluded paths = %v, want empty", second.ExcludedPaths)
	}
	if *second.ServerAddr != "localhost:9090" {
		t.Fatalf("second default ServerAddr = %q, want localhost:9090", *second.ServerAddr)
	}
	if first.ServerAddr == second.ServerAddr {
		t.Fatal("DefaultConfig calls share the ServerAddr pointer")
	}
}

func TestMetricsConfig_ClonesCallerReferences(t *testing.T) {
	buckets := []float64{1}
	serverAddr := "localhost:9091"
	cfg := Config{
		DurationBuckets: buckets,
		ServerAddr:      &serverAddr,
	}.WithDefaults()

	buckets[0] = 99
	serverAddr = "changed"

	if cfg.DurationBuckets[0] != 1 {
		t.Fatalf("WithDefaults retained the caller duration buckets: %v", cfg.DurationBuckets)
	}
	if *cfg.ServerAddr != "localhost:9091" {
		t.Fatalf("WithDefaults retained the caller ServerAddr pointer: %q", *cfg.ServerAddr)
	}
}

func TestMetricsConfig_CustomLabels(t *testing.T) {
	customLabels := func(r *http.Request) map[string]string {
		return map[string]string{
			"region": "us-east-1",
		}
	}

	cfg := Config{
		Endpoint:        "/custom-metrics",
		ServerAddr:      new("localhost:9091"),
		DurationBuckets: []float64{0.1, 0.5, 1.0},
		SizeBuckets:     []float64{1000, 10000},
		ExcludedPaths:   []string{"/health", "/readyz"},
		PathLabelFunc:   func(p string) string { return "/normalized" },
		CustomLabels:    customLabels,
	}

	zhtest.AssertEqual(t, "/custom-metrics", cfg.Endpoint)
	zhtest.AssertNotNil(t, cfg.ServerAddr)
	zhtest.AssertEqual(t, "localhost:9091", *cfg.ServerAddr)
	zhtest.AssertEqual(t, 3, len(cfg.DurationBuckets))
	zhtest.AssertEqual(t, 2, len(cfg.SizeBuckets))
	zhtest.AssertEqual(t, []string{"/health", "/readyz"}, cfg.ExcludedPaths)

	result := cfg.PathLabelFunc("/api/users/123")
	zhtest.AssertEqual(t, "/normalized", result)

	zhtest.AssertNotNil(t, cfg.CustomLabels)
	labels := cfg.CustomLabels(nil)
	zhtest.AssertEqual(t, "us-east-1", labels["region"])
}

func TestMetricsConfig_EmptyServerAddr(t *testing.T) {
	// Empty ServerAddr means metrics are served on the main server
	cfg := Config{
		ServerAddr: new(""),
		Endpoint:   "/metrics",
	}

	zhtest.AssertNotNil(t, cfg.ServerAddr)
	zhtest.AssertEqual(t, "", *cfg.ServerAddr)
}

func TestMetricsConfig_IncludedPaths(t *testing.T) {
	t.Run("custom included paths", func(t *testing.T) {
		cfg := Config{
			Endpoint:      "/metrics",
			IncludedPaths: []string{"/api/public", "/health"},
		}
		zhtest.AssertEqual(t, 2, len(cfg.IncludedPaths))
		zhtest.AssertEqual(t, "/api/public", cfg.IncludedPaths[0])
	})

	t.Run("empty included paths", func(t *testing.T) {
		cfg := Config{
			IncludedPaths: []string{},
		}
		zhtest.AssertNotNil(t, cfg.IncludedPaths)
		zhtest.AssertEqual(t, 0, len(cfg.IncludedPaths))
	})

	t.Run("nil included paths", func(t *testing.T) {
		cfg := Config{
			IncludedPaths: nil,
		}
		zhtest.AssertNil(t, cfg.IncludedPaths)
	})
}
