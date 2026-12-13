#!/usr/bin/env bash
# Install the Go-based bug-bounty tools Hackbot's registry can invoke.
#
#   ./scripts/install-go-tools.sh
#
# Binaries land in $(go env GOPATH)/bin (usually ~/go/bin). Docker Compose
# mounts that directory at /opt/hackbot-tools; native runs need it on PATH.
set -euo pipefail
command -v go >/dev/null || { echo "Go 1.26+ is required" >&2; exit 2; }
GOBIN_DIR="$(go env GOPATH)/bin"
mkdir -p "$GOBIN_DIR"
export GOBIN="$GOBIN_DIR"

packages=(
  github.com/projectdiscovery/subfinder/v2/cmd/subfinder@latest
  github.com/projectdiscovery/dnsx/cmd/dnsx@latest
  github.com/projectdiscovery/httpx/cmd/httpx@latest
  github.com/projectdiscovery/katana/cmd/katana@latest
  github.com/projectdiscovery/nuclei/v3/cmd/nuclei@latest
  github.com/projectdiscovery/naabu/v2/cmd/naabu@latest
  github.com/projectdiscovery/tlsx/cmd/tlsx@latest
  github.com/projectdiscovery/urlfinder/cmd/urlfinder@latest
  github.com/projectdiscovery/cdncheck/cmd/cdncheck@latest
  github.com/PentestPad/subzy@latest
  github.com/dwisiswant0/crlfuzz/cmd/crlfuzz@latest
  github.com/bitquark/shortscan/cmd/shortscan@latest
  github.com/fullstorydev/grpcurl/cmd/grpcurl@latest
  github.com/hahwul/dalfox/v2@latest
  github.com/lc/gau/v2/cmd/gau@latest
  github.com/tomnomnom/waybackurls@latest
  github.com/tomnomnom/assetfinder@latest
  github.com/jaeles-project/gospider@latest
  github.com/hakluke/hakrawler@latest
  github.com/ffuf/ffuf/v2@latest
)

for pkg in "${packages[@]}"; do
  echo "==> go install $pkg"
  go install "$pkg"
done
echo "Installed into $GOBIN_DIR"
echo "Ensure that directory is on PATH (or mounted at /opt/hackbot-tools in Docker)."
