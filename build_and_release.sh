#!/usr/bin/env bash
set -euo pipefail
VER="$(cat VERSION)"
echo "1) Running MunimJi v${VER} Python self-checks..."
python3 pc_agent/tests/run_self_checks.py
if command -v go >/dev/null 2>&1; then
  echo "2) Testing & cross-compiling Go Windows binary..."
  (cd go_agent && go vet ./... && go test -race ./... && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w" -o "bin/MunimJi-${VER}.exe" ./cmd/munimji)
else
  echo "2) Go not installed locally — skip Go compile."
fi
if command -v npm >/dev/null 2>&1; then
  echo "3) Building mobile PWA..."
  (cd mobile_app && npm install && npm run build)
else
  echo "3) npm not installed locally — skip PWA build."
fi
echo "Build step finished."
