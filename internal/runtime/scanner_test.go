package runtime

import (
	"io"
	"log/slog"
	"testing"

	"github.com/clean-dependency-project/cdprun/internal/config"
)

func TestManager_initClamAVScanner(t *testing.T) {
	runtime := func(verification bool) *config.Config {
		rt := config.Runtime{Enabled: true}
		rt.Verification.Enabled = verification
		return &config.Config{Runtimes: map[string]config.Runtime{"python": rt}}
	}

	tests := []struct {
		name   string
		config *config.Config
		skip   bool
		want   bool
	}{
		{name: "verification enabled", config: runtime(true), want: true},
		{name: "verification disabled", config: runtime(false), want: true},
		{name: "runtime missing from the config", config: &config.Config{}, want: true},
		{name: "no config", config: nil, want: true},
		{name: "scan skipped", config: runtime(true), skip: true, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
			m := NewManager(NewRegistry(), nil, logger, logger)
			m.SetConfig(tt.config)
			if tt.skip {
				m.SkipMalwareScan()
			}

			if err := m.initClamAVScanner("python"); err != nil {
				t.Fatalf("initClamAVScanner() error = %v", err)
			}
			if got := m.clamavScanner != nil; got != tt.want {
				t.Errorf("scanner created = %v, want %v", got, tt.want)
			}
		})
	}
}
