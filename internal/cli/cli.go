// Package cli provides a unified command-line interface for the runtime download system.
// It supports YAML configuration files and integrates with all runtime providers.
package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/urfave/cli/v2"

	"github.com/clean-dependency-project/cdprun/internal/config"
	"github.com/clean-dependency-project/cdprun/internal/endoflife"
	gh "github.com/clean-dependency-project/cdprun/internal/github"
	"github.com/clean-dependency-project/cdprun/internal/packaging"
	"github.com/clean-dependency-project/cdprun/internal/platform"
	"github.com/clean-dependency-project/cdprun/internal/promotion"
	"github.com/clean-dependency-project/cdprun/internal/runtime"
	intellijAdapter "github.com/clean-dependency-project/cdprun/internal/runtimes/intellij"
	nodejsAdapter "github.com/clean-dependency-project/cdprun/internal/runtimes/nodejs"
	pycharmAdapter "github.com/clean-dependency-project/cdprun/internal/runtimes/pycharm"
	pythonAdapter "github.com/clean-dependency-project/cdprun/internal/runtimes/python"
	temurinAdapter "github.com/clean-dependency-project/cdprun/internal/runtimes/temurin"
	tomcatAdapter "github.com/clean-dependency-project/cdprun/internal/runtimes/tomcat"
	vscodeAdapter "github.com/clean-dependency-project/cdprun/internal/runtimes/vscode"
	yarnAdapter "github.com/clean-dependency-project/cdprun/internal/runtimes/yarn"
	"github.com/clean-dependency-project/cdprun/internal/sitegen"
	"github.com/clean-dependency-project/cdprun/internal/storage"
)

// DownloadResult represents a download operation result for JSON output
type DownloadResult struct {
	Runtime    string `json:"runtime"`
	Version    string `json:"version"`
	Platform   string `json:"platform"`
	URL        string `json:"url"`
	LocalPath  string `json:"local_path"`
	FileSize   int64  `json:"file_size"`
	Success    bool   `json:"success"`
	Error      string `json:"error,omitempty"`
	DurationMs int64  `json:"duration_ms"`
}

// DownloadSummary represents the summary of download operations for JSON output
type DownloadSummary struct {
	Runtime    string           `json:"runtime"`
	Version    string           `json:"version"`
	TotalFiles int              `json:"total_files"`
	Successful int              `json:"successful"`
	Failed     int              `json:"failed"`
	OutputDir  string           `json:"output_dir"`
	Results    []DownloadResult `json:"results"`
}

// NewApp creates and configures the main CLI application.
func NewApp() *cli.App {
	return &cli.App{
		Name:     "cdprun",
		Usage:    "Download and manage runtime binaries",
		Version:  "1.0.0",
		Compiled: time.Now(),
		Authors: []*cli.Author{
			{
				Name:  "Clean Dependency Project",
				Email: "info@example.com",
			},
		},
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "config",
				Aliases: []string{"c"},
				Value:   "runtime-registry.yaml",
				Usage:   "path to runtime registry configuration file",
				EnvVars: []string{"CDPRUN_CONFIG"},
			},
			&cli.StringFlag{
				Name:    "log-level",
				Value:   "info",
				Usage:   "log level for structured JSON output (debug, info, warn, error)",
				EnvVars: []string{"CDPRUN_LOG_LEVEL"},
			},
		},
		Commands: []*cli.Command{
			{
				Name:  "download",
				Usage: "Download runtime binaries from runtime-registry.yaml",
				Flags: []cli.Flag{
					&cli.StringFlag{
						Name:    "runtime",
						Aliases: []string{"r"},
						Usage:   "runtime name (nodejs, python, tomcat, yarn, temurin, vscode, intellij_idea_ultimate, pycharm). If not specified, downloads all enabled runtimes from config",
					},
					&cli.StringFlag{
						Name:    "version",
						Aliases: []string{"v"},
						Usage:   "version to download (e.g., 20, 20.19.5). If not specified, downloads all supported versions from policy",
					},
					&cli.BoolFlag{
						Name:  "exact",
						Usage: "download exact version (no pattern matching)",
					},
					&cli.StringSliceFlag{
						Name:    "platform",
						Aliases: []string{"p"},
						Usage:   "target platforms (e.g., windows-x64, linux-x64, darwin-arm64)",
					},
					&cli.StringFlag{
						Name:  "output-dir",
						Value: "./downloads",
						Usage: "output directory for downloads",
					},
					&cli.IntFlag{
						Name:  "concurrency",
						Value: 5,
						Usage: "number of concurrent downloads",
					},
					&cli.BoolFlag{
						Name:  "verify",
						Value: true,
						Usage: "verify downloads using checksums",
					},
					&cli.BoolFlag{
						Name:    "skip-malware-scan",
						Usage:   "skip the ClamAV scan",
						EnvVars: []string{"CDPRUN_SKIP_MALWARE_SCAN"},
					},
					&cli.StringFlag{
						Name:  "output",
						Value: "text",
						Usage: "output format (text, json)",
					},
				},
				Action: downloadRuntime,
			},
			{
				Name:  "sitegen",
				Usage: "Generate static HTML site from release database",
				Flags: []cli.Flag{
					&cli.StringFlag{
						Name:     "db",
						Usage:    "path to SQLite database file",
						Required: false, // Will use config if not provided
						EnvVars:  []string{"SITEGEN_DB"},
					},
					&cli.StringFlag{
						Name:     "out",
						Usage:    "output directory for generated HTML files",
						Required: true,
						EnvVars:  []string{"SITEGEN_OUT"},
					},
					&cli.BoolFlag{
						Name:  "dry-run",
						Usage: "validate without writing files",
					},
					&cli.StringFlag{
						Name:    "unsupported-file",
						Usage:   "path to YAML/JSON file listing unsupported runtime version prefixes (overrides registry config)",
						EnvVars: []string{"SITEGEN_UNSUPPORTED_FILE"},
					},
				},
				Action: sitegenCommand,
			},
			{
				Name:  "package",
				Usage: "Build OS packages (RPM/APK) from verified downloads (phase 2)",
				Subcommands: []*cli.Command{
					{
						Name:  "rpm",
						Usage: "Build an RPM from a verified download (phase 2)",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "runtime", Required: true, Usage: "runtime name (nodejs, python, ...)"},
							&cli.StringFlag{Name: "version", Required: true, Usage: "runtime version to package (e.g., 22.15.0)"},
							&cli.StringFlag{Name: "package-name", Usage: "override RPM package name (default: OSPO-<runtime>)"},
							&cli.StringFlag{Name: "install-prefix", Usage: "override install prefix (default: /export/apps/citools/OSPO-<runtime>/<version>)"},
							&cli.StringFlag{Name: "release", Value: "1", Usage: "RPM release value"},
							&cli.StringFlag{Name: "arch", Value: "x86_64", Usage: "target architecture label (metadata)"},
							&cli.StringFlag{Name: "out-dir", Value: "./packages", Usage: "output directory for built packages"},
							&cli.StringFlag{Name: "output", Value: "json", Usage: "output format (json)"},
							&cli.StringFlag{Name: "db", Usage: "path to downloads.db to resolve input artifact"},
							&cli.StringFlag{Name: "input-platform", Value: "linux", Usage: "platform to select from downloads.db"},
							&cli.StringFlag{Name: "input-arch", Value: "x64", Usage: "arch to select from downloads.db"},
							&cli.StringFlag{Name: "input-path", Usage: "path to input artifact (when --db not used)"},
							&cli.StringFlag{Name: "input-sha256", Usage: "sha256 of input artifact (when --db not used)"},
							&cli.StringFlag{Name: "input-mode", Usage: "input mode (payload-dir, archive-tarball)"},
							&cli.StringFlag{Name: "payload-dir", Usage: "payload root dir (required for input-mode=payload-dir)"},
						},
						Action: packageRPM,
					},
					{
						Name:  "apk",
						Usage: "Build an APK from a verified download (phase 3)",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "runtime", Required: true, Usage: "runtime name (nodejs, python, ...)"},
							&cli.StringFlag{Name: "version", Required: true, Usage: "runtime version to package (e.g., 22.15.0)"},
							&cli.StringFlag{Name: "package-name", Usage: "override APK package name (default: OSPO-<runtime>)"},
							&cli.StringFlag{Name: "install-prefix", Usage: "override install prefix (default: /export/apps/citools/OSPO-<runtime>/<version>)"},
							&cli.StringFlag{Name: "release", Value: "1", Usage: "APK release value"},
							&cli.StringFlag{Name: "arch", Value: "x86_64", Usage: "target architecture label (metadata)"},
							&cli.StringFlag{Name: "out-dir", Value: "./packages", Usage: "output directory for built packages"},
							&cli.StringFlag{Name: "output", Value: "json", Usage: "output format (json)"},
							&cli.StringFlag{Name: "db", Usage: "path to downloads.db to resolve input artifact"},
							&cli.StringFlag{Name: "input-platform", Value: "linux", Usage: "platform to select from downloads.db"},
							&cli.StringFlag{Name: "input-arch", Value: "x64", Usage: "arch to select from downloads.db"},
							&cli.StringFlag{Name: "input-path", Usage: "path to input artifact (when --db not used)"},
							&cli.StringFlag{Name: "input-sha256", Usage: "sha256 of input artifact (when --db not used)"},
							&cli.StringFlag{Name: "input-mode", Usage: "input mode (payload-dir, archive-tarball)"},
							&cli.StringFlag{Name: "payload-dir", Usage: "payload root dir (required for input-mode=payload-dir)"},
						},
						Action: packageAPK,
					},
					{
						Name:  "promote",
						Usage: "Promote tested package artifacts into releases DB (phase 4)",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "db", Required: true, Usage: "path to downloads.db"},
							&cli.StringFlag{Name: "manifest", Required: true, Usage: "path to package manifest JSON"},
							&cli.StringFlag{Name: "test-results", Required: true, Usage: "path to package test results JSON"},
							&cli.StringFlag{Name: "output", Value: "json", Usage: "output format (json)"},
						},
						Action: packagePromote,
					},
					{
						Name:  "execute",
						Usage: "Run manifest-driven package build/test executors in containers (phase 2)",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "manifest", Required: true, Usage: "path to resolved package manifest JSON"},
							&cli.StringFlag{Name: "stage", Value: "all", Usage: "execution stage (all, build, test)"},
							&cli.StringFlag{Name: "build-results", Required: true, Usage: "path to write build results JSON"},
							&cli.StringFlag{Name: "test-results", Required: true, Usage: "path to write test results JSON"},
							&cli.StringFlag{Name: "built-manifest", Required: true, Usage: "path to write built manifest JSON"},
							&cli.StringFlag{Name: "tested-manifest", Required: true, Usage: "path to write tested manifest JSON"},
							&cli.StringFlag{Name: "output", Value: "json", Usage: "output format (json)"},
						},
						Action: packageExecute,
					},
				},
			},
		},
	}
}

func newRunID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate run_id: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

func detectDefaultInputMode(inputPath, payloadDir string) packaging.InputMode {
	if strings.TrimSpace(payloadDir) != "" {
		return packaging.InputModePayloadDir
	}

	lower := strings.ToLower(strings.TrimSpace(inputPath))
	switch {
	case strings.HasSuffix(lower, ".tar.gz"),
		strings.HasSuffix(lower, ".tgz"),
		strings.HasSuffix(lower, ".tar.xz"),
		strings.HasSuffix(lower, ".tar.bz2"),
		strings.HasSuffix(lower, ".tar"):
		return packaging.InputModeArchiveTarball
	default:
		return packaging.InputModePayloadDir
	}
}

func packageRPM(c *cli.Context) error {
	outputFormat := c.String("output")
	logLevel := ParseLogLevelOrDefault(c.String("log-level"))
	stdout, stderr := NewLoggersWithOutputFormat(logLevel, outputFormat)

	if outputFormat != "json" {
		return fmt.Errorf("only json output is supported")
	}

	runtimeName := c.String("runtime")
	version := c.String("version")

	packageName := strings.TrimSpace(c.String("package-name"))
	if packageName == "" {
		packageName = "OSPO-" + runtimeName
	}
	installPrefix := strings.TrimSpace(c.String("install-prefix"))
	if installPrefix == "" {
		installPrefix = fmt.Sprintf("/export/apps/citools/%s/%s", packageName, version)
	}

	inputMode := packaging.InputMode(strings.TrimSpace(c.String("input-mode")))

	input := packaging.InputInfo{
		Path:   strings.TrimSpace(c.String("input-path")),
		SHA256: strings.TrimSpace(c.String("input-sha256")),
	}

	dbPath := strings.TrimSpace(c.String("db"))
	if dbPath != "" {
		db, err := storage.InitDB(storage.Config{DatabasePath: dbPath, LogLevel: "silent"})
		if err != nil {
			return fmt.Errorf("open db: %w", err)
		}
		defer func() {
			if closeErr := db.Close(); closeErr != nil {
				stderr.Error("close db", "error", closeErr)
			}
		}()

		platform := c.String("input-platform")
		arch := c.String("input-arch")

		dl, err := db.GetDownload(runtimeName, version, platform, arch)
		if err != nil {
			return fmt.Errorf("resolve download input: %w", err)
		}
		if dl.VerificationStatus != "success" {
			return fmt.Errorf("download is not verified (status=%s) for %s@%s %s-%s", dl.VerificationStatus, runtimeName, version, platform, arch)
		}
		if strings.TrimSpace(dl.LocalPath) == "" {
			return fmt.Errorf("download LocalPath is empty for %s@%s %s-%s", runtimeName, version, platform, arch)
		}
		if strings.TrimSpace(dl.ContentSHA256) == "" {
			return fmt.Errorf("download ContentSHA256 is empty for %s@%s %s-%s", runtimeName, version, platform, arch)
		}

		input = packaging.InputInfo{
			Path:      dl.LocalPath,
			SHA256:    dl.ContentSHA256,
			SourceURL: dl.SourceURL,
			RunID:     dl.RunID,
		}
	}
	if inputMode == "" {
		inputMode = detectDefaultInputMode(input.Path, c.String("payload-dir"))
	}

	req := packaging.BuildRequest{
		Runtime:       runtimeName,
		Version:       version,
		PackageType:   packaging.PackageTypeRPM,
		PackageName:   packageName,
		Release:       c.String("release"),
		Arch:          c.String("arch"),
		InstallPrefix: installPrefix,
		InputMode:     inputMode,
		Input:         input,
		PayloadDir:    c.String("payload-dir"),
		OutDir:        c.String("out-dir"),
	}

	stdout.Info("starting package build",
		"runtime", req.Runtime,
		"version", req.Version,
		"package_type", req.PackageType,
		"package_name", req.PackageName,
		"install_prefix", req.InstallPrefix,
		"input_mode", req.InputMode,
		"input_path", req.Input.Path,
		"out_dir", req.OutDir)

	result, err := packaging.Build(c.Context, packaging.RealRunner{}, req)
	if err != nil {
		stderr.Error("package build failed", "error", err)
		return err
	}

	out, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal result: %w", err)
	}
	fmt.Println(string(out))
	return nil
}

func packageAPK(c *cli.Context) error {
	outputFormat := c.String("output")
	logLevel := ParseLogLevelOrDefault(c.String("log-level"))
	stdout, stderr := NewLoggersWithOutputFormat(logLevel, outputFormat)

	if outputFormat != "json" {
		return fmt.Errorf("only json output is supported")
	}

	runtimeName := c.String("runtime")
	version := c.String("version")

	packageName := strings.TrimSpace(c.String("package-name"))
	if packageName == "" {
		packageName = "OSPO-" + runtimeName
	}
	installPrefix := strings.TrimSpace(c.String("install-prefix"))
	if installPrefix == "" {
		installPrefix = fmt.Sprintf("/export/apps/citools/%s/%s", packageName, version)
	}

	inputMode := packaging.InputMode(strings.TrimSpace(c.String("input-mode")))

	input := packaging.InputInfo{
		Path:   strings.TrimSpace(c.String("input-path")),
		SHA256: strings.TrimSpace(c.String("input-sha256")),
	}

	dbPath := strings.TrimSpace(c.String("db"))
	if dbPath != "" {
		db, err := storage.InitDB(storage.Config{DatabasePath: dbPath, LogLevel: "silent"})
		if err != nil {
			return fmt.Errorf("open db: %w", err)
		}
		defer func() {
			if closeErr := db.Close(); closeErr != nil {
				stderr.Error("close db", "error", closeErr)
			}
		}()

		platform := c.String("input-platform")
		arch := c.String("input-arch")

		dl, err := db.GetDownload(runtimeName, version, platform, arch)
		if err != nil {
			return fmt.Errorf("resolve download input: %w", err)
		}
		if dl.VerificationStatus != "success" {
			return fmt.Errorf("download is not verified (status=%s) for %s@%s %s-%s", dl.VerificationStatus, runtimeName, version, platform, arch)
		}
		if strings.TrimSpace(dl.LocalPath) == "" {
			return fmt.Errorf("download LocalPath is empty for %s@%s %s-%s", runtimeName, version, platform, arch)
		}
		if strings.TrimSpace(dl.ContentSHA256) == "" {
			return fmt.Errorf("download ContentSHA256 is empty for %s@%s %s-%s", runtimeName, version, platform, arch)
		}

		input = packaging.InputInfo{
			Path:      dl.LocalPath,
			SHA256:    dl.ContentSHA256,
			SourceURL: dl.SourceURL,
			RunID:     dl.RunID,
		}
	}
	if inputMode == "" {
		inputMode = detectDefaultInputMode(input.Path, c.String("payload-dir"))
	}

	req := packaging.BuildRequest{
		Runtime:       runtimeName,
		Version:       version,
		PackageType:   packaging.PackageTypeAPK,
		PackageName:   packageName,
		Release:       c.String("release"),
		Arch:          c.String("arch"),
		InstallPrefix: installPrefix,
		InputMode:     inputMode,
		Input:         input,
		PayloadDir:    c.String("payload-dir"),
		OutDir:        c.String("out-dir"),
	}

	stdout.Info("starting package build",
		"runtime", req.Runtime,
		"version", req.Version,
		"package_type", req.PackageType,
		"package_name", req.PackageName,
		"install_prefix", req.InstallPrefix,
		"input_mode", req.InputMode,
		"input_path", req.Input.Path,
		"out_dir", req.OutDir)

	result, err := packaging.Build(c.Context, packaging.RealRunner{}, req)
	if err != nil {
		stderr.Error("package build failed", "error", err)
		return err
	}

	out, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal result: %w", err)
	}
	fmt.Println(string(out))
	return nil
}

func packagePromote(c *cli.Context) error {
	outputFormat := c.String("output")
	logLevel := ParseLogLevelOrDefault(c.String("log-level"))
	stdout, stderr := NewLoggersWithOutputFormat(logLevel, outputFormat)

	if outputFormat != "json" {
		return fmt.Errorf("only json output is supported")
	}

	dbPath := strings.TrimSpace(c.String("db"))
	manifestPath := strings.TrimSpace(c.String("manifest"))
	testResultsPath := strings.TrimSpace(c.String("test-results"))

	db, err := storage.InitDB(storage.Config{DatabasePath: dbPath, LogLevel: "silent"})
	if err != nil {
		return fmt.Errorf("open db: %w", err)
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			stderr.Error("close db", "error", closeErr)
		}
	}()

	stdout.Info("starting package promotion",
		"manifest", manifestPath,
		"test_results", testResultsPath)

	manifest, err := ReadPackageManifest(manifestPath)
	if err != nil {
		return fmt.Errorf("read package manifest: %w", err)
	}
	uploader, err := BuildPromotionUploader(c.String("config"), os.Getenv("GITHUB_TOKEN"), manifest)
	if err != nil {
		return fmt.Errorf("build promotion uploader: %w", err)
	}

	summary, err := PromoteTestedPackagesFromFilesWithUploader(db, manifestPath, testResultsPath, uploader)
	out, marshalErr := json.MarshalIndent(summary, "", "  ")
	if marshalErr != nil {
		return fmt.Errorf("marshal promotion summary: %w", marshalErr)
	}
	fmt.Println(string(out))
	if err != nil {
		if errors.Is(err, promotion.ErrBlocked) {
			stderr.Error("package promotion blocked",
				"eligible_entries", summary.EligibleEntries,
				"blocked_entries", summary.BlockedEntries)
			return err
		}
		stderr.Error("package promotion failed", "error", err)
		return err
	}

	releaseTagsByRuntime := make(map[string]string)
	for _, target := range manifest.Targets {
		runtimeName := strings.TrimSpace(target.Runtime)
		version := strings.TrimSpace(target.Version)
		if runtimeName == "" || version == "" {
			continue
		}
		if _, exists := releaseTagsByRuntime[runtimeName]; exists {
			continue
		}
		release, getErr := db.GetRelease(runtimeName, version)
		if getErr != nil {
			stderr.Warn("failed to resolve release tag for evidence upload", "runtime", runtimeName, "version", version, "error", getErr)
			continue
		}
		tag := strings.TrimSpace(release.ReleaseTag)
		if tag != "" {
			releaseTagsByRuntime[runtimeName] = tag
		}
	}
	workspaceDir, wdErr := os.Getwd()
	if wdErr != nil {
		stderr.Warn("failed to resolve working directory for RPM audit upload", "error", wdErr)
		workspaceDir = ""
	}
	if err := UploadPromotionEvidenceFiles(uploader, releaseTagsByRuntime, testResultsPath, workspaceDir); err != nil {
		stderr.Error("failed to upload promotion evidence files", "error", err)
		return err
	}

	stdout.Info("package promotion completed",
		"eligible_entries", summary.EligibleEntries,
		"promoted_entries", summary.PromotedEntries)
	return nil
}

// initDB initializes the database connection based on the provided configuration.
// Returns an error if the database file cannot be created or opened.
func initDB(cfg *config.Config) (*storage.DB, error) {
	return storage.InitDB(storage.Config{
		DatabasePath: cfg.Config.Storage.DatabasePath,
		LogLevel:     "warn",
	})
}

// initializeManager creates a runtime manager with registered adapters based on config.
func initializeManager(configPath string, db *storage.DB, stdout, stderr *slog.Logger) (*runtime.Manager, *config.Config, error) {
	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to load config: %w", err)
	}

	eolClient := endoflife.NewClient(endoflife.DefaultConfig())
	registry := runtime.NewRegistry()

	enabledRuntimes := cfg.GetEnabledRuntimes()
	for runtimeName, runtimeConfig := range enabledRuntimes {
		switch runtimeName {
		case "nodejs":
			adapter := nodejsAdapter.NewAdapterWithConfig(eolClient, &runtimeConfig, &cfg.Config, stdout, stderr)
			if err := registry.Register("nodejs", adapter); err != nil {
				return nil, nil, fmt.Errorf("failed to register nodejs adapter: %w", err)
			}
			stdout.Info("registered runtime adapter",
				"runtime", runtimeName,
				"endoflife_product", runtimeConfig.EndOfLifeProduct,
				"policy_file", runtimeConfig.PolicyFile)
		case "python":
			adapter := pythonAdapter.NewAdapterWithConfig(eolClient, &runtimeConfig, &cfg.Config, stdout, stderr)
			if err := registry.Register("python", adapter); err != nil {
				return nil, nil, fmt.Errorf("failed to register python adapter: %w", err)
			}
			stdout.Info("registered runtime adapter",
				"runtime", runtimeName,
				"endoflife_product", runtimeConfig.EndOfLifeProduct,
				"policy_file", runtimeConfig.PolicyFile)
		case "tomcat":
			adapter := tomcatAdapter.NewAdapterWithConfig(eolClient, &runtimeConfig, &cfg.Config, stdout, stderr)
			if err := registry.Register("tomcat", adapter); err != nil {
				return nil, nil, fmt.Errorf("failed to register tomcat adapter: %w", err)
			}
			stdout.Info("registered runtime adapter",
				"runtime", runtimeName,
				"endoflife_product", runtimeConfig.EndOfLifeProduct,
				"policy_file", runtimeConfig.PolicyFile)
		case "yarn":
			adapter := yarnAdapter.NewAdapterWithConfig(eolClient, &runtimeConfig, &cfg.Config, stdout, stderr)
			if err := registry.Register("yarn", adapter); err != nil {
				return nil, nil, fmt.Errorf("failed to register yarn adapter: %w", err)
			}
			stdout.Info("registered runtime adapter",
				"runtime", runtimeName,
				"endoflife_product", runtimeConfig.EndOfLifeProduct,
				"policy_file", runtimeConfig.PolicyFile)
		case "temurin":
			adapter := temurinAdapter.NewAdapterWithConfig(&runtimeConfig, &cfg.Config, stdout, stderr)
			if err := registry.Register("temurin", adapter); err != nil {
				return nil, nil, fmt.Errorf("failed to register temurin adapter: %w", err)
			}
			stdout.Info("registered runtime adapter",
				"runtime", runtimeName,
				"version_source", "adoptium",
				"policy_file", runtimeConfig.PolicyFile)
		case "vscode":
			adapter := vscodeAdapter.NewAdapterWithConfig(&runtimeConfig, &cfg.Config, stdout, stderr)
			if err := registry.Register("vscode", adapter); err != nil {
				return nil, nil, fmt.Errorf("failed to register vscode adapter: %w", err)
			}
			stdout.Info("registered runtime adapter",
				"runtime", runtimeName,
				"endoflife_product", runtimeConfig.EndOfLifeProduct,
				"policy_file", runtimeConfig.PolicyFile)
		case "intellij_idea_ultimate":
			adapter := intellijAdapter.NewAdapterWithConfig(&runtimeConfig, &cfg.Config, stdout, stderr)
			if err := registry.Register("intellij_idea_ultimate", adapter); err != nil {
				return nil, nil, fmt.Errorf("failed to register intellij adapter: %w", err)
			}
			stdout.Info("registered runtime adapter",
				"runtime", runtimeName,
				"endoflife_product", runtimeConfig.EndOfLifeProduct,
				"policy_file", runtimeConfig.PolicyFile)
		case "pycharm":
			adapter := pycharmAdapter.NewAdapterWithConfig(&runtimeConfig, &cfg.Config, stdout, stderr)
			if err := registry.Register("pycharm", adapter); err != nil {
				return nil, nil, fmt.Errorf("failed to register pycharm adapter: %w", err)
			}
			stdout.Info("registered runtime adapter",
				"runtime", runtimeName,
				"endoflife_product", runtimeConfig.EndOfLifeProduct,
				"policy_file", runtimeConfig.PolicyFile)
		default:
			stderr.Warn("unsupported runtime", "runtime", runtimeName)
		}
	}

	manager := runtime.NewManager(registry, db, stdout, stderr)
	manager.SetConfig(cfg) // Enable ClamAV if configured
	return manager, cfg, nil
}

// parsePlatforms parses platform strings into platform.Platform objects.
func parsePlatforms(platformStrs []string) ([]platform.Platform, error) {
	if len(platformStrs) == 0 {
		// Default to current platform
		currentPlatform := platform.CurrentPlatform()
		return []platform.Platform{currentPlatform}, nil
	}

	var platforms []platform.Platform
	for _, platformStr := range platformStrs {
		plat, err := platform.FindPlatform(platformStr)
		if err != nil {
			return nil, fmt.Errorf("invalid platform %q: %w", platformStr, err)
		}
		platforms = append(platforms, plat)
	}
	return platforms, nil
}

// downloadRuntime implements the download command.
func downloadRuntime(c *cli.Context) error {
	runtimeName := c.String("runtime")
	version := c.String("version")
	platformStrs := c.StringSlice("platform")
	outputDir := c.String("output-dir")
	concurrency := c.Int("concurrency")
	outputFormat := c.String("output")

	// Create loggers from CLI flag with output format awareness
	logLevel := ParseLogLevelOrDefault(c.String("log-level"))
	stdout, stderr := NewLoggersWithOutputFormat(logLevel, outputFormat)

	stdout.Info("starting download",
		"runtime", runtimeName,
		"version", version,
		"platforms", platformStrs,
		"output_dir", outputDir,
		"concurrency", concurrency)

	// Load configuration
	cfg, err := config.LoadConfig(c.String("config"))
	if err != nil {
		stderr.Error("failed to load config", "error", err)
		return fmt.Errorf("failed to load config: %w", err)
	}

	// Initialize database
	db, err := initDB(cfg)
	if err != nil {
		stderr.Error("failed to initialize database", "error", err)
		return fmt.Errorf("failed to initialize database: %w", err)
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			// Log close error but don't fail - we're in cleanup
			stderr.Warn("failed to close database", "error", closeErr)
		}
	}()

	// Initialize manager (loads policy, registers adapters with endoflife client)
	manager, cfg, err := initializeManager(c.String("config"), db, stdout, stderr)
	if err != nil {
		stderr.Error("failed to initialize manager", "error", err)
		return fmt.Errorf("failed to initialize manager: %w", err)
	}

	if c.Bool("skip-malware-scan") {
		stderr.Warn("malware scan skipped: files are recorded without a ClamAV scan")
		manager.SkipMalwareScan()
	}

	runID, err := newRunID()
	if err != nil {
		stderr.Error("failed to generate run_id", "error", err)
		return err
	}
	manager.SetRunID(runID)
	stdout.Info("generated run correlation id", "run_id", runID)

	// Determine which runtimes to download
	var runtimesToDownload []string
	if runtimeName == "" {
		// No runtime specified - download all enabled runtimes from config
		enabledRuntimes := cfg.GetEnabledRuntimes()
		for name := range enabledRuntimes {
			runtimesToDownload = append(runtimesToDownload, name)
		}
		stdout.Info("no runtime specified, downloading all enabled runtimes from config",
			"runtimes", runtimesToDownload)
	} else {
		// Specific runtime requested
		runtimeConfig, exists := cfg.GetRuntimeConfig(runtimeName)
		if !exists {
			stderr.Error("runtime not configured", "runtime", runtimeName)
			return fmt.Errorf("runtime %s not configured or disabled", runtimeName)
		}
		if !runtimeConfig.Enabled {
			stderr.Error("runtime is disabled", "runtime", runtimeName)
			return fmt.Errorf("runtime %s is disabled in configuration", runtimeName)
		}
		runtimesToDownload = []string{runtimeName}
	}

	// Download each runtime
	failed := downloadEach(runtimesToDownload, func(runtime string) error {
		stdout.Info("processing runtime", "runtime", runtime)

		err := downloadSingleRuntime(c, manager, cfg, db, runtime, version, platformStrs, outputDir, concurrency, outputFormat, stdout, stderr)
		if err != nil {
			stderr.Error("runtime download failed", "runtime", runtime, "error", err)
		}
		return err
	})

	stdout.Info("all runtimes processed",
		"total", len(runtimesToDownload),
		"successful", len(runtimesToDownload)-len(failed),
		"failed", len(failed))

	resolveResult, err := ResolvePackagingTargets(cfg, db, PackagingResolveOptions{RunID: runID})
	if err != nil {
		stderr.Error("failed to resolve packaging targets", "run_id", runID, "error", err)
		return fmt.Errorf("resolve packaging targets: %w", err)
	}

	stdout.Info("resolved packaging targets",
		"run_id", runID,
		"target_count", len(resolveResult.Targets),
		"skipped_count", len(resolveResult.Skipped))

	manifest := NewResolvedPackageManifest(runID, resolveResult)
	manifestPath := filepath.Join(outputDir, "package-manifest.resolved.json")
	if err := WritePackageManifest(manifestPath, manifest); err != nil {
		stderr.Error("failed to write resolved package manifest", "path", manifestPath, "error", err)
		return fmt.Errorf("write resolved package manifest: %w", err)
	}
	stdout.Info("wrote resolved package manifest",
		"path", manifestPath,
		"run_id", runID,
		"target_count", len(manifest.Targets))

	return failedRuntimesError(failed, len(runtimesToDownload))
}

// downloadEach downloads every runtime, even after one fails, and returns the
// names of the runtimes that failed, sorted.
func downloadEach(runtimes []string, download func(runtime string) error) []string {
	var failed []string
	for _, runtime := range runtimes {
		if err := download(runtime); err != nil {
			failed = append(failed, runtime)
		}
	}
	sort.Strings(failed)
	return failed
}

// failedRuntimesError returns nil when no runtime failed.
func failedRuntimesError(failed []string, total int) error {
	if len(failed) == 0 {
		return nil
	}
	return fmt.Errorf("download failed for %d of %d runtimes: %s", len(failed), total, strings.Join(failed, ", "))
}

// downloadFailures counts what went wrong while downloading one runtime.
type downloadFailures struct {
	versions int // versions that could not be downloaded at all
	files    int // files that failed to download, verify or scan
}

// err returns nil when nothing failed.
func (f downloadFailures) err() error {
	if f.versions == 0 && f.files == 0 {
		return nil
	}
	return fmt.Errorf("%d versions and %d files failed to download, verify or scan", f.versions, f.files)
}

// downloadSingleRuntime handles downloading a single runtime
func downloadSingleRuntime(c *cli.Context, manager *runtime.Manager, cfg *config.Config, db *storage.DB, runtimeName, version string, platformStrs []string, outputDir string, concurrency int, outputFormat string, stdout, stderr *slog.Logger) error {
	// Get runtime configuration
	runtimeConfig, exists := cfg.GetRuntimeConfig(runtimeName)
	if !exists {
		return fmt.Errorf("runtime %s not configured or disabled", runtimeName)
	}

	// Determine platforms to download
	var platforms []platform.Platform
	var err error
	if len(platformStrs) == 0 && cfg.Config.AutoDownloadAllPlatforms {
		// Use all configured platforms from the YAML config
		platforms = runtimeConfig.GetConfiguredPlatforms()
		stdout.Info("auto-downloading for all configured platforms",
			"platforms", getClassifiersFromPlatforms(platforms))
	} else {
		// Parse user-specified platforms
		platforms, err = parsePlatforms(platformStrs)
		if err != nil {
			stderr.Error("failed to parse platforms", "error", err)
			return err
		}
		stdout.Info("downloading for specified platforms", "platforms", platformStrs)
	}

	// Create output directory
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		stderr.Error("failed to create output directory", "output_dir", outputDir, "error", err)
		return fmt.Errorf("failed to create output directory: %w", err)
	}

	// Get runtime provider
	provider, err := manager.GetProvider(runtimeName)
	if err != nil {
		stderr.Error("failed to get provider", "runtime", runtimeName, "error", err)
		return fmt.Errorf("failed to get provider: %w", err)
	}

	// Determine versions to download
	var versionsToDownload []runtime.VersionInfo

	if version == "" {
		if strings.EqualFold(runtimeName, "vscode") {
			stdout.Info("vscode runtime skips policy and always uses latest metadata")
			versionsToDownload, err = provider.GetMaintainedVersions(context.Background())
			if err != nil {
				stderr.Error("failed to get maintained versions", "runtime", runtimeName, "error", err)
				return fmt.Errorf("failed to get maintained versions: %w", err)
			}
			if len(versionsToDownload) == 0 {
				stderr.Warn("no supported versions found")
				return fmt.Errorf("no supported versions found")
			}
		} else {
			// No version specified - try policy file first, then fallback to API
			policyFilePath := runtimeConfig.PolicyFile
			if policyFilePath == "" {
				policyFilePath = filepath.Join("policies", runtimeName+"-policy.json")
			}

			if _, err := os.Stat(policyFilePath); err == nil {
				stdout.Info("found policy file, using it for version discovery", "path", policyFilePath)

				allVersions, err := manager.ListVersions(context.Background(), runtimeName)
				if err != nil {
					stderr.Error("failed to list versions", "runtime", runtimeName, "error", err)
					return fmt.Errorf("failed to list versions: %w", err)
				}
				versionSource := "endoflife.date"
				if provider.GetEndOfLifeProduct() == "" {
					versionSource = runtimeName + " upstream API"
				}
				stdout.Info("retrieved versions", "runtime", runtimeName, "source", versionSource, "version_count", len(allVersions))

				// Load policy file
				policyVersions, err := provider.LoadPolicy(policyFilePath)
				if err != nil {
					stderr.Error("failed to load policy", "policy_file", policyFilePath, "error", err)
					return fmt.Errorf("failed to load policy: %w", err)
				}
				stdout.Info("loaded policy file", "policy_file", policyFilePath, "policy_version_count", len(policyVersions))

				// Apply policy to filter supported versions
				supportedVersions, err := provider.ApplyPolicy(allVersions, policyVersions)
				if err != nil {
					stderr.Error("failed to apply policy", "error", err)
					return fmt.Errorf("failed to apply policy: %w", err)
				}
				stdout.Info("filtered by policy", "supported_count", len(supportedVersions))

				versionsToDownload = supportedVersions
			} else {
				// No policy file - use endoflife.date API
				stdout.Info("no policy file found, using endoflife.date API for version discovery", "runtime", runtimeName)
				versionsToDownload, err = provider.GetMaintainedVersions(context.Background())
				if err != nil {
					stderr.Error("failed to get maintained versions", "runtime", runtimeName, "error", err)
					return fmt.Errorf("failed to get maintained versions: %w", err)
				}
				stdout.Info("discovered maintained versions from API", "count", len(versionsToDownload))
			}

			if len(versionsToDownload) == 0 {
				stderr.Warn("no supported versions found")
				return fmt.Errorf("no supported versions found")
			}
		}
	} else {
		// Specific version requested
		exactMatch := c.Bool("exact")
		versionInfo, err := manager.GetLatestVersion(context.Background(), runtimeName, runtime.VersionOptions{
			VersionPattern:  version,
			ExactMatch:      exactMatch,
			LTSOnly:         false,
			RecommendedOnly: false,
		})
		if err != nil {
			stderr.Error("failed to get version info",
				"runtime", runtimeName,
				"version", version,
				"error", err)
			return fmt.Errorf("failed to get version info: %w", err)
		}

		stdout.Info("resolved version",
			"runtime", runtimeName,
			"requested_version", version,
			"resolved_version", versionInfo.Version,
			"latest_patch", versionInfo.LatestPatch)

		versionsToDownload = []runtime.VersionInfo{versionInfo}
	}

	// Load ignore configuration if specified
	var ignoreConfig config.IgnoreConfig
	if cfg.Config.IgnoreFile != "" {
		ignoreConfig, err = config.LoadIgnoreConfig(cfg.Config.IgnoreFile)
		if err != nil {
			stderr.Warn("failed to load ignore config", "ignore_file", cfg.Config.IgnoreFile, "error", err)
			ignoreConfig = config.IgnoreConfig{} // Use empty config on error
		} else {
			stdout.Debug("loaded ignore configuration", "ignore_file", cfg.Config.IgnoreFile)
		}
	}

	// Load unsupported-versions configuration if specified.
	unsupportedCfg, unsuppErr := config.LoadUnsupportedConfig(cfg.Config.UnsupportedFile)
	if unsuppErr != nil {
		stderr.Warn("failed to load unsupported versions config", "unsupported_file", cfg.Config.UnsupportedFile, "error", unsuppErr)
		unsupportedCfg = config.UnsupportedConfig{}
	} else {
		ruleCount := 0
		for _, rules := range unsupportedCfg {
			ruleCount += len(rules)
		}
		stdout.Debug("loaded unsupported versions config", "unsupported_file", cfg.Config.UnsupportedFile, "rule_count", ruleCount)
	}

	// For batch path (no explicit --version): skip versions marked unsupported.
	// For explicit --version path: warn but still proceed (user intent override).
	versionsToDownload = applyUnsupportedFilter(runtimeName, version, versionsToDownload, unsupportedCfg, stderr)

	// Download all versions
	var allResults []DownloadResult
	totalSuccess := 0
	totalFailed := 0
	failedFiles := 0

	// Collect all successful downloads for aggregated release
	var successfulVersions []versionDownload

	for _, versionInfo := range versionsToDownload {
		stdout.Info("processing version",
			"runtime", runtimeName,
			"version", versionInfo.Version,
			"latest_patch", versionInfo.LatestPatch)

		// Filter platforms based on ignore configuration
		var filteredPlatforms []platform.Platform
		for _, plat := range platforms {
			if ignoreConfig.IsPlatformIgnored(runtimeName, versionInfo.LatestPatch, plat.OS, plat.Arch) {
				stdout.Debug("skipping ignored platform",
					"runtime", runtimeName,
					"version", versionInfo.LatestPatch,
					"platform", plat.Classifier)
				continue
			}
			filteredPlatforms = append(filteredPlatforms, plat)
		}

		if len(filteredPlatforms) == 0 {
			stdout.Info("all platforms ignored for version",
				"runtime", runtimeName,
				"version", versionInfo.Version)
			continue
		}

		// Download runtime
		// This calls:
		// - Policy validation (internal/runtimes/nodejs)
		// - Database check for duplicates (internal/runtime)
		// - Download files (internal/runtime + internal/runtimes/nodejs)
		// - Verify checksums + GPG (internal/runtimes/nodejs)
		// - Record to database (internal/runtime)
		results, err := manager.DownloadRuntime(
			context.Background(),
			runtimeName,
			versionInfo,
			filteredPlatforms,
			outputDir,
			concurrency,
		)

		if err != nil {
			stderr.Error("download failed for version",
				"runtime", runtimeName,
				"version", versionInfo.Version,
				"error", err)
			// Continue with next version instead of failing entirely
			totalFailed++
			continue
		}

		// Log per-version summary
		successCount := 0
		for _, result := range results {
			if result.Error == nil {
				successCount++
				stdout.Info("download completed",
					"version", versionInfo.Version,
					"url", result.URL,
					"local_path", result.LocalPath,
					"size_bytes", result.FileSize,
					"duration_ms", result.Duration.Milliseconds())
			} else {
				stderr.Error("download failed",
					"version", versionInfo.Version,
					"url", result.URL,
					"local_path", result.LocalPath,
					"error", result.Error)
			}

			// Convert to DownloadResult for summary
			var errorMsg string
			if result.Error != nil {
				errorMsg = result.Error.Error()
			}

			platformStr := ""
			if len(platforms) > 0 {
				platformStr = platforms[0].Classifier
			}

			allResults = append(allResults, DownloadResult{
				Runtime:    runtimeName,
				Version:    versionInfo.Version,
				Platform:   platformStr,
				URL:        result.URL,
				LocalPath:  result.LocalPath,
				FileSize:   result.FileSize,
				Success:    result.Error == nil,
				Error:      errorMsg,
				DurationMs: result.Duration.Milliseconds(),
			})
		}

		// Include version in release only when this run produced at least
		// one successful runtime download.
		if successCount > 0 {
			totalSuccess++
			// Collect for aggregated release
			successfulVersions = append(successfulVersions, versionDownload{
				version: versionInfo.LatestPatch,
				results: results,
			})
		}

		failedFiles += len(results) - successCount

		stdout.Info("version download summary",
			"runtime", runtimeName,
			"version", versionInfo.Version,
			"total_files", len(results),
			"successful", successCount,
			"failed", len(results)-successCount)
	}

	// Handle aggregated auto-release if enabled and we have successful downloads
	if runtimeConfig.Release.AutoRelease && len(successfulVersions) > 0 {
		if err := handleAggregatedAutoRelease(runtimeName, successfulVersions, outputDir, &runtimeConfig.Release, db, stdout, stderr); err != nil {
			stderr.Error("aggregated auto-release failed", "error", err)
			return fmt.Errorf("aggregated auto-release failed: %w", err)
		}
	}

	stdout.Info("overall download summary",
		"runtime", runtimeName,
		"versions_processed", len(versionsToDownload),
		"versions_successful", totalSuccess,
		"versions_failed", totalFailed,
		"total_files", len(allResults))

	// Create structured output for JSON
	summary := DownloadSummary{
		Runtime:    runtimeName,
		Version:    fmt.Sprintf("%d versions", len(versionsToDownload)),
		TotalFiles: len(allResults),
		Successful: totalSuccess,
		Failed:     totalFailed,
		OutputDir:  outputDir,
		Results:    allResults,
	}

	// Output results based on format
	if outputFormat == "json" {
		output, err := json.MarshalIndent(summary, "", "  ")
		if err != nil {
			return fmt.Errorf("failed to marshal JSON: %w", err)
		}
		fmt.Println(string(output))
	}

	return downloadFailures{versions: totalFailed, files: failedFiles}.err()
}

// getClassifiersFromPlatforms extracts platform classifiers for display.
func getClassifiersFromPlatforms(platforms []platform.Platform) []string {
	var classifiers []string
	for _, p := range platforms {
		classifiers = append(classifiers, p.Classifier)
	}
	return classifiers
}

// versionDownload represents download results for a single version.
type versionDownload struct {
	version string
	results []runtime.DownloadResult
}

// handleAggregatedAutoRelease creates a single aggregated GitHub release for multiple downloaded versions.
// This function is called after successful downloads when auto_release is enabled.
// It fails immediately if GITHUB_TOKEN is not set, as it's required for creating releases.
// In GitHub Actions, GITHUB_TOKEN is automatically provided if the workflow has 'contents: write' permission.
func handleAggregatedAutoRelease(
	runtimeName string,
	successfulVersions []versionDownload,
	outputDir string,
	releaseConfig *config.ReleaseConfig,
	db *storage.DB,
	stdout, stderr *slog.Logger,
) error {
	if len(successfulVersions) == 0 {
		return nil
	}

	stdout.Info("auto_release enabled, creating aggregated GitHub release",
		"runtime", runtimeName,
		"version_count", len(successfulVersions))

	// Get GitHub token from environment
	// In GitHub Actions, this is automatically provided if workflow has 'contents: write' permission
	token := os.Getenv("GITHUB_TOKEN")
	if token == "" {
		return fmt.Errorf("GITHUB_TOKEN environment variable is required for auto_release")
	}

	// Create GitHub client
	githubClient, err := gh.NewClient(token, releaseConfig.GitHubRepository)
	if err != nil {
		return fmt.Errorf("failed to create GitHub client: %w", err)
	}

	// Initialize release manager
	releaseManager, err := NewReleaseManager(releaseConfig, githubClient, db, stdout, stderr)
	if err != nil {
		return fmt.Errorf("failed to initialize release manager: %w", err)
	}

	if releaseManager == nil {
		return fmt.Errorf("release manager is nil (auto_release may be disabled)")
	}

	// Extract versions list
	var versions []string
	var allResults []runtime.DownloadResult
	for _, vd := range successfulVersions {
		versions = append(versions, vd.version)
		allResults = append(allResults, vd.results...)
	}

	// Create aggregated release with all artifacts
	release, err := releaseManager.CreateAggregatedRelease(
		runtimeName,
		versions,
		allResults,
		outputDir,
		releaseConfig,
	)
	if err != nil {
		return fmt.Errorf("failed to create aggregated release: %w", err)
	}

	// Release is nil when there are no artifacts to upload
	if release == nil {
		stdout.Info("no release created - no artifacts to upload",
			"runtime", runtimeName,
			"versions", versions)
		return nil
	}

	stdout.Info("aggregated release created successfully",
		"tag", release.ReleaseTag,
		"url", release.ReleaseURL,
		"versions", versions)

	return nil
}

// sitegenCommand implements the sitegen command.
func sitegenCommand(c *cli.Context) error {
	outputDir := c.String("out")
	dryRun := c.Bool("dry-run")

	// Create loggers
	logLevel := ParseLogLevelOrDefault(c.String("log-level"))
	stdout, stderr := NewLoggers(logLevel)

	// Always load the registry config so we can read UnsupportedFile even when --db is supplied.
	configPath := c.String("config")
	cfg, cfgErr := config.LoadConfig(configPath)

	// Determine database path: flag takes precedence, then registry config.
	dbPath := c.String("db")
	if dbPath == "" {
		if cfgErr != nil {
			return fmt.Errorf("failed to load config: %w", cfgErr)
		}
		dbPath = cfg.Config.Storage.DatabasePath
		if dbPath == "" {
			return fmt.Errorf("database path not specified and not found in config")
		}
	}

	// Resolve unsupported-versions file: --unsupported-file flag overrides, then registry config.
	unsupportedFile := c.String("unsupported-file")
	if unsupportedFile == "" && cfgErr == nil {
		unsupportedFile = cfg.Config.UnsupportedFile
	}
	unsupportedCfg, err := config.LoadUnsupportedConfig(unsupportedFile)
	if err != nil {
		return fmt.Errorf("failed to load unsupported versions config: %w", err)
	}
	if unsupportedFile != "" {
		stdout.Info("loaded unsupported versions config", "file", unsupportedFile, "runtimes", len(unsupportedCfg))
	}

	// Open database
	db, err := storage.InitDB(storage.Config{
		DatabasePath: dbPath,
		LogLevel:     "silent", // Database logs are verbose, suppress them
	})
	if err != nil {
		return fmt.Errorf("failed to initialize database: %w", err)
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			stderr.Error("failed to close database", "error", closeErr)
		}
	}()

	// Create generator
	generator := sitegen.NewGenerator(db, stdout)

	// Generate site
	opts := sitegen.GenerateOptions{
		OutputDir:           outputDir,
		DryRun:              dryRun,
		UnsupportedVersions: unsupportedCfg,
	}

	if err := generator.Generate(c.Context, opts); err != nil {
		return fmt.Errorf("site generation failed: %w", err)
	}

	stdout.Info("site generation completed successfully")
	return nil
}

// applyUnsupportedFilter applies the unsupported-versions policy to versionsToDownload.
//
// Batch mode (requestedVersion == ""): versions whose LatestPatch matches a rule are
// removed from the list and a structured Warn is emitted for each one.
//
// Explicit mode (requestedVersion != ""): versions are kept but a Warn is still emitted
// so operators are informed; the user knowingly requested an unsupported version.
func applyUnsupportedFilter(
	runtimeName, requestedVersion string,
	versions []runtime.VersionInfo,
	uc config.UnsupportedConfig,
	logger *slog.Logger,
) []runtime.VersionInfo {
	if len(uc) == 0 {
		return versions
	}
	if requestedVersion != "" {
		// Explicit: warn only.
		for _, vi := range versions {
			if uc.IsVersionUnsupported(runtimeName, vi.LatestPatch) {
				rule := uc.FindMatchingRule(runtimeName, vi.LatestPatch)
				eolDate := ""
				if rule != nil {
					eolDate = rule.EOLDate
				}
				logger.Warn("downloading explicitly requested version that is unsupported",
					"runtime", runtimeName,
					"version", vi.LatestPatch,
					"eol_date", eolDate)
			}
		}
		return versions
	}
	// Batch: skip unsupported.
	kept := versions[:0:0]
	for _, vi := range versions {
		if uc.IsVersionUnsupported(runtimeName, vi.LatestPatch) {
			rule := uc.FindMatchingRule(runtimeName, vi.LatestPatch)
			eolDate := ""
			if rule != nil {
				eolDate = rule.EOLDate
			}
			logger.Warn("skipping unsupported version",
				"runtime", runtimeName,
				"version", vi.LatestPatch,
				"eol_date", eolDate)
			continue
		}
		kept = append(kept, vi)
	}
	return kept
}
