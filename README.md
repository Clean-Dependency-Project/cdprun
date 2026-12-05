# CDPRun

[![codecov](https://codecov.io/gh/Clean-Dependency-Project/cdprun/graph/badge.svg?token=MV8YMFTM89)](https://codecov.io/gh/Clean-Dependency-Project/cdprun)
[![Go Reference](https://pkg.go.dev/badge/github.com/clean-dependency-project/cdprun.svg)](https://pkg.go.dev/github.com/clean-dependency-project/cdprun)
[![golangci-lint](https://github.com/Clean-Dependency-Project/cdprun/actions/workflows/build.yaml/badge.svg?branch=main)](https://github.com/Clean-Dependency-Project/cdprun/actions/workflows/build.yaml)

CDPRun is a tool for downloading and managing runtime binaries like Node.js, Python, and more.
It is designed to be a single tool that can be used to download and manage runtime binaries for a variety of languages and frameworks.

## Added comment 11/16/2026
## Why CDPRun?

We wanted a tool that will provide us a unified way to download and manage runtime binaries with  security attestation and we wanted a way to download via nexus proxy repository without having to download the binaries from the internet.

## How it works?

CDPRun will download these binaries based on a policy file and publish them as a GitHub Release.

It uses endoflife.date API to get the latest version of the runtime and download the binaries from the internet.

It verifies the integrity of the downloaded binaries using a checksum file , gpg signature and clamav malware scanning.

There is a static website generated which uses the GitHub Release as a source of truth.

## External URLs

Hosts the repo connects to for runtime/library updates. Allow these on restricted networks (e.g. behind a proxy or Zscaler).

### Runtime version and release sources

| Host | Used for | Defined in |
|---|---|---|
| `https://endoflife.date/api/v1` (also `/api/nodejs.json`, `/api/python.json`) | EOL and version data | `internal/endoflife/endoflife.go`, `internal/runtimes/nodejs/nodejs.go`, `internal/runtimes/python/python.go` |
| `https://www.python.org/ftp/python` | Python source and binaries | `runtime-registry.yaml` |
| `https://nodejs.org/dist` | Node.js binaries, `SHASUMS256.txt`, `.sig`, `.asc` | `runtime-registry.yaml`, `internal/nodejs/download.go` |
| `https://api.adoptium.net/v3/assets/version` | Temurin JDK | `runtime-registry.yaml` |
| `https://archive.apache.org/dist/tomcat` | Tomcat | `runtime-registry.yaml` |
| `https://github.com/yarnpkg/yarn/releases/download` | Yarn | `runtime-registry.yaml` |
| `https://update.code.visualstudio.com` | VS Code | `runtime-registry.yaml` |
| `https://data.services.jetbrains.com/products/releases` | IntelliJ and PyCharm | `runtime-registry.yaml` |
| `https://api.github.com`, `github.com` | GitHub Releases (go-github client) | `internal/github/client.go` |
| `keyserver.ubuntu.com` | GPG key lookup | `internal/config/config.go` |

### Published index and Nexus mirror

- `https://clean-dependency-project.github.io/cdprun/simple/{index,nodejs,tomcat,python}/index.json` (GitHub Pages index; `settings.json`, `config/nexus_mirror.json`)
- `http://localhost:8081` is the local Nexus (`config/nexus_*.json`), not external.

### Signing and verification

- `rekor.sigstore.dev` and `fulcio.sigstore.dev` are referenced by the embedded trusted root `internal/sigstore/trusted-root-public-good.json`.
- OIDC issuers in the registry (`https://github.com/login/oauth`, `https://accounts.google.com`) are identity strings, not connections.

### CI and build

- `github.com/<repo>/releases/download/...` and `github.com/oras-project/oras/releases/download/v1.2.0/...`
- `go install oras.land/oras/cmd/oras@v1.3.0` through the Go module proxy
- `www.python.org/ftp/python/...` for Python source in the RPM and APK builds (`Makefile`, `build-python.yaml`)
- GitHub Actions (`checkout`, `setup-go`, `upload-artifact`, `download-artifact`, `configure-pages`, `deploy-pages`, `golangci-lint-action`, `codecov-action`), which upload coverage to `codecov.io`
- `yum` and `apk` distro package repositories in the packaging jobs

### Go dependencies

- Modules in `go.mod` are fetched through `GOPROXY` (default `proxy.golang.org`) and verified against `sum.golang.org`.

### lineaje-sbom (separate module)

- `https://lineaje-identity-service.v2.prod.veedna.com/...`
- `https://lineaje-gpt-service.v2.prod.veedna.com/...`
- `https://scim-service.v2.prod.veedna.com/...`

### Allowlist summary

`github.com`, `api.github.com`, `*.github.io`, `endoflife.date`, `nodejs.org`, `www.python.org`, `api.adoptium.net`, `archive.apache.org`, `update.code.visualstudio.com`, `data.services.jetbrains.com`, `keyserver.ubuntu.com`, `proxy.golang.org`, `sum.golang.org`, `codecov.io`.

## Is it production ready?

It is still Work in Progress 

