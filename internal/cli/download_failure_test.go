package cli

import (
	"errors"
	"reflect"
	"testing"
)

func TestDownloadEach(t *testing.T) {
	tests := []struct {
		name       string
		runtimes   []string
		failing    map[string]bool
		wantFailed []string
	}{
		{
			name:     "every runtime downloads",
			runtimes: []string{"nodejs", "python"},
		},
		{
			name:       "one runtime fails and the rest still run",
			runtimes:   []string{"temurin", "nodejs", "python"},
			failing:    map[string]bool{"nodejs": true},
			wantFailed: []string{"nodejs"},
		},
		{
			name:       "failed runtimes are reported in a stable order",
			runtimes:   []string{"yarn", "tomcat", "nodejs"},
			failing:    map[string]bool{"yarn": true, "nodejs": true},
			wantFailed: []string{"nodejs", "yarn"},
		},
		{
			name: "no runtimes",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var attempted []string
			failed := downloadEach(tt.runtimes, func(runtime string) error {
				attempted = append(attempted, runtime)
				if tt.failing[runtime] {
					return errors.New("upstream is down")
				}
				return nil
			})

			if !reflect.DeepEqual(attempted, tt.runtimes) {
				t.Errorf("attempted %v, want every runtime: %v", attempted, tt.runtimes)
			}
			if !reflect.DeepEqual(failed, tt.wantFailed) {
				t.Errorf("downloadEach() = %v, want %v", failed, tt.wantFailed)
			}
		})
	}
}

func TestFailedRuntimesError(t *testing.T) {
	tests := []struct {
		name    string
		failed  []string
		total   int
		wantErr string
	}{
		{
			name:  "nothing failed",
			total: 8,
		},
		{
			name:    "one runtime failed",
			failed:  []string{"nodejs"},
			total:   8,
			wantErr: "download failed for 1 of 8 runtimes: nodejs",
		},
		{
			name:    "several runtimes failed",
			failed:  []string{"nodejs", "yarn"},
			total:   8,
			wantErr: "download failed for 2 of 8 runtimes: nodejs, yarn",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := failedRuntimesError(tt.failed, tt.total)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("failedRuntimesError() = %v, want nil", err)
			case tt.wantErr != "" && (err == nil || err.Error() != tt.wantErr):
				t.Errorf("failedRuntimesError() = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestDownloadFailuresErr(t *testing.T) {
	tests := []struct {
		name     string
		failures downloadFailures
		wantErr  string
	}{
		{
			name: "nothing failed",
		},
		{
			name:     "a version could not be downloaded",
			failures: downloadFailures{versions: 1},
			wantErr:  "1 versions and 0 files failed to download, verify or scan",
		},
		{
			name:     "a file failed verification",
			failures: downloadFailures{files: 2},
			wantErr:  "0 versions and 2 files failed to download, verify or scan",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.failures.err()
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("err() = %v, want nil", err)
			case tt.wantErr != "" && (err == nil || err.Error() != tt.wantErr):
				t.Errorf("err() = %v, want %q", err, tt.wantErr)
			}
		})
	}
}
