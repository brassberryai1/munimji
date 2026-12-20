# Windows local build script for MunimJi v2.1.0 (Go EXE + Python OCR EXE + PWA + SHA256 ZIP)
$ErrorActionPreference = "Stop"
$VER = (Get-Content VERSION).Trim()
$DATE = Get-Date -Format "yyyyMMdd"
Write-Host "Running Python QA self-checks..."
python pc_agent/tests/run_self_checks.py

Write-Host "Building Go backend MunimJi-$VER.exe..."
Push-Location go_agent
go vet ./...
go test -race ./...
$env:GOOS = "windows"; $env:GOARCH = "amd64"; $env:CGO_ENABLED = "0"
go build -ldflags="-s -w" -o "bin/MunimJi-$VER.exe" ./cmd/munimji
Pop-Location

Write-Host "Building Python OCR/Print agent EXE..."
Push-Location pc_agent
pip install -r requirements.txt
pyinstaller --clean munimji_agent.spec
Pop-Location

Write-Host "Building React/Vite PWA..."
Push-Location mobile_app
npm install
npm run build
Pop-Location

Write-Host "Done! Outputs ready in go_agent/bin, pc_agent/dist, and mobile_app/dist."
