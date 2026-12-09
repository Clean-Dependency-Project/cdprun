package cli

import (
	"testing"

	"github.com/urfave/cli/v2"
)

func TestDownloadCommand_SkipMalwareScanFlag(t *testing.T) {
	for _, command := range NewApp().Commands {
		if command.Name != "download" {
			continue
		}
		for _, flag := range command.Flags {
			skip, ok := flag.(*cli.BoolFlag)
			if !ok || skip.Name != "skip-malware-scan" {
				continue
			}
			if skip.Value {
				t.Error("skip-malware-scan defaults to true, want the scan on by default")
			}
			if len(skip.EnvVars) != 1 || skip.EnvVars[0] != "CDPRUN_SKIP_MALWARE_SCAN" {
				t.Errorf("EnvVars = %v, want [CDPRUN_SKIP_MALWARE_SCAN]", skip.EnvVars)
			}
			return
		}
	}
	t.Fatal("download command has no skip-malware-scan flag")
}
