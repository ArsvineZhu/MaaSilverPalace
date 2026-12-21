param(
    [switch]$NoLaunch,
    [switch]$Repair,
    [switch]$NoMirror
)

$ErrorActionPreference = "Stop"
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)

$Root = Split-Path -Parent $PSScriptRoot
$Uv = Join-Path $Root "bin\uv.exe"
if (-not (Test-Path -LiteralPath $Uv)) {
    throw "Missing bundled uv binary: $Uv"
}

$env:UV_PYTHON_INSTALL_DIR = Join-Path $Root ".python"
$env:UV_PYTHON_PREFERENCE = "only-managed"
$env:UV_PROJECT_ENVIRONMENT = Join-Path $Root ".venv"
$env:UV_CACHE_DIR = Join-Path $Root ".uv-cache"
$env:UV_LINK_MODE = "copy"
$env:PYTHONUTF8 = "1"

function Test-ManagedPython {
    $ErrorActionPreference = "Continue"
    & $Uv python find --managed-python 3.14 *> $null
    return ($LASTEXITCODE -eq 0)
}

function Test-VenvImports {
    param([string]$MaafwPath = (Join-Path $Root "maafw"))
    $py = Join-Path $Root ".venv\Scripts\python.exe"
    if (-not (Test-Path -LiteralPath $py)) {
        return $false
    }
    $oldMaafw = $env:MAAFW_BINARY_PATH
    $oldCheckSrc = $env:MAASP_CHECK_SRC
    $env:MAAFW_BINARY_PATH = $MaafwPath
    $env:MAASP_CHECK_SRC = Join-Path $Root "src"
    try {
        $ErrorActionPreference = "Continue"
        & $py -c "import os, sys; sys.path.insert(0, os.environ['MAASP_CHECK_SRC']); import maasp.platform.config, maasp.domains.dailies.profile, maa, cv2, numpy, jsonschema" *> $null
        return ($LASTEXITCODE -eq 0)
    } finally {
        $env:MAAFW_BINARY_PATH = $oldMaafw
        $env:MAASP_CHECK_SRC = $oldCheckSrc
    }
}

function Install-ManagedPython {
    if ((-not $Repair) -and (Test-ManagedPython)) {
        Write-Host "[1/5] Python 3.14 already installed."
        return
    }
    $mirrors = if ($NoMirror) {
        @("")
    } else {
        @(
            "https://registry.npmmirror.com/-/binary/python-build-standalone",
            "https://mirrors.nju.edu.cn/github-release/astral-sh/python-build-standalone",
            ""
        )
    }
    foreach ($mirror in $mirrors) {
        if ($mirror) {
            Write-Host "[1/5] Installing Python 3.14 via mirror: $mirror"
            $env:UV_PYTHON_INSTALL_MIRROR = $mirror
        } else {
            Write-Host "[1/5] Installing Python 3.14 from official upstream..."
            Remove-Item Env:UV_PYTHON_INSTALL_MIRROR -ErrorAction SilentlyContinue
        }
        $ErrorActionPreference = "Continue"
        & $Uv python install --no-bin 3.14
        $code = $LASTEXITCODE
        $ErrorActionPreference = "Stop"
        if ($code -eq 0) {
            return
        }
        Write-Warning "Python install failed (exit $code), trying next source..."
    }
    throw "Failed to install managed Python 3.14 from all configured sources."
}

function Install-Dependencies {
    $venvDir = Join-Path $Root ".venv"
    $venvPy = Join-Path $venvDir "Scripts\python.exe"
    $maafwCandidate = Join-Path $venvDir "Lib\site-packages\maa\bin"
    $checkPath = if (Test-Path -LiteralPath $maafwCandidate) { $maafwCandidate } else { Join-Path $Root "maafw" }
    if ((-not $Repair) -and (Test-VenvImports -MaafwPath $checkPath)) {
        Write-Host "[2/5] Locked Python dependencies already ready."
        return
    }
    $reqPath = Join-Path $PSScriptRoot "requirements.lock.txt"
    if (-not (Test-Path -LiteralPath $reqPath)) {
        throw "Missing hash-locked requirements file: $reqPath"
    }
    if ($Repair -or -not (Test-Path -LiteralPath $venvPy)) {
        Write-Host "[2/5] Creating isolated .venv with Python 3.14..."
        $ErrorActionPreference = "Continue"
        & $Uv venv --python 3.14 --clear $venvDir
        $venvCode = $LASTEXITCODE
        $ErrorActionPreference = "Stop"
        if ($venvCode -ne 0) {
            throw "Failed to create virtual environment (exit $venvCode)."
        }
    }
    $indexes = if ($NoMirror) {
        @("https://pypi.org/simple/")
    } else {
        @(
            "https://mirrors.aliyun.com/pypi/simple/",
            "https://mirrors.cloud.tencent.com/pypi/simple/",
            "https://pypi.org/simple/"
        )
    }
    foreach ($index in $indexes) {
        Write-Host "[2/5] Installing hash-verified dependencies via: $index"
        $ErrorActionPreference = "Continue"
        & $Uv pip install --python $venvPy --require-hashes --default-index $index -r $reqPath
        $code = $LASTEXITCODE
        $ErrorActionPreference = "Stop"
        if ($code -eq 0) {
            return
        }
        Write-Warning "Dependency install failed (exit $code), trying next index..."
    }
    throw "Failed to install hash-verified Python dependencies from all configured indexes."
}

function Sync-MaafwBinaries {
    $src = Join-Path $Root ".venv\Lib\site-packages\maa\bin"
    $dst = Join-Path $Root "maafw"
    if (-not (Test-Path -LiteralPath $src)) {
        throw "MaaFramework bin directory not found: $src"
    }
    $sentinel = Join-Path $dst "MaaFramework.dll"
    if ((-not $Repair) -and (Test-Path -LiteralPath $sentinel)) {
        Write-Host "[3/5] MaaFramework binaries already synced."
        return
    }
    Write-Host "[3/5] Syncing MaaFramework native binaries to maafw\..."
    New-Item -ItemType Directory -Force -Path $dst | Out-Null
    Copy-Item -Path (Join-Path $src "*") -Destination $dst -Recurse -Force
}

function Get-FileSha256Lower {
    param([string]$Path)
    $sha = [System.Security.Cryptography.SHA256]::Create()
    $stream = [System.IO.File]::OpenRead($Path)
    try {
        $bytes = $sha.ComputeHash($stream)
        return ([System.BitConverter]::ToString($bytes) -replace "-", "").ToLowerInvariant()
    } finally {
        $stream.Dispose()
        $sha.Dispose()
    }
}

function Download-OcrModels {
    $manifestPath = Join-Path $PSScriptRoot "ocr_manifest.json"
    if (-not (Test-Path -LiteralPath $manifestPath)) {
        throw "Missing OCR manifest: $manifestPath"
    }
    $manifest = Get-Content -LiteralPath $manifestPath -Raw -Encoding UTF8 | ConvertFrom-Json
    $targetDir = Join-Path $Root "resource\base\model\ocr"
    New-Item -ItemType Directory -Force -Path $targetDir | Out-Null
    $curl = Get-Command "curl.exe" -ErrorAction SilentlyContinue

    foreach ($entry in $manifest.files) {
        $target = Join-Path $targetDir $entry.name
        $expectedHash = ([string]$entry.sha256).ToLowerInvariant()
        if ((-not $Repair) -and (Test-Path -LiteralPath $target)) {
            if ((Get-FileSha256Lower -Path $target) -eq $expectedHash) {
                Write-Host "[4/5] OCR model verified: $($entry.name)"
                continue
            }
            Write-Warning "OCR model checksum mismatch for $($entry.name), re-downloading..."
        }

        $urls = @($entry.urls)
        if ($NoMirror) {
            $official = @($urls | Where-Object { $_ -like "https://raw.githubusercontent.com/*" })
            $rest = @($urls | Where-Object { $_ -notlike "https://raw.githubusercontent.com/*" })
            $urls = @($official + $rest)
        }

        $part = "$target.part"
        $downloaded = $false
        foreach ($url in $urls) {
            if (Test-Path -LiteralPath $part) {
                Remove-Item -LiteralPath $part -Force -ErrorAction SilentlyContinue
            }
            Write-Host "[4/5] Downloading $($entry.name) from: $url"
            $ok = $false
            if ($curl) {
                $ErrorActionPreference = "Continue"
                & $curl.Source -fL --retry 2 --connect-timeout 15 --max-time 300 --progress-bar -o $part $url
                $ok = ($LASTEXITCODE -eq 0)
                $ErrorActionPreference = "Stop"
            } else {
                try {
                    Invoke-WebRequest -Uri $url -OutFile $part -TimeoutSec 300 -UseBasicParsing
                    $ok = $true
                } catch {
                    $ok = $false
                }
            }
            if (-not $ok -or -not (Test-Path -LiteralPath $part)) {
                Write-Warning "Download failed from $url, trying next mirror..."
                Remove-Item -LiteralPath $part -Force -ErrorAction SilentlyContinue
                continue
            }
            $actualHash = Get-FileSha256Lower -Path $part
            if ($actualHash -ne $expectedHash) {
                Write-Warning "SHA-256 mismatch for $($entry.name) from $url (expected $expectedHash, got $actualHash), trying next mirror..."
                Remove-Item -LiteralPath $part -Force -ErrorAction SilentlyContinue
                continue
            }
            Move-Item -LiteralPath $part -Destination $target -Force
            Write-Host "[4/5] Verified $($entry.name) ($expectedHash)."
            $downloaded = $true
            break
        }
        if (-not $downloaded) {
            throw "Failed to download and verify OCR model $($entry.name) from all configured mirrors."
        }
    }
}

Write-Host "=== MaaSilverPalace Runtime Setup ==="
Write-Host "Bundle root: $Root"

Install-ManagedPython
Install-Dependencies
Sync-MaafwBinaries
Download-OcrModels

Write-Host "[5/5] Running runtime self-check..."
$py = Join-Path $Root ".venv\Scripts\python.exe"
$pretask = Join-Path $Root "agent\pretask_launch.py"
$oldMaafw = $env:MAAFW_BINARY_PATH
$env:MAAFW_BINARY_PATH = Join-Path $Root "maafw"
try {
    & $py $pretask
    if ($LASTEXITCODE -ne 0) {
        throw "pretask_launch.py failed with exit code $LASTEXITCODE"
    }
    if (-not (Test-VenvImports)) {
        throw "Runtime import self-check failed."
    }
} finally {
    $env:MAAFW_BINARY_PATH = $oldMaafw
}

$cacheDir = Join-Path $Root ".uv-cache"
if (Test-Path -LiteralPath $cacheDir) {
    Remove-Item -LiteralPath $cacheDir -Recurse -Force -ErrorAction SilentlyContinue
}

Write-Host "=== Setup complete ==="
if (-not $NoLaunch) {
    $exe = Join-Path $Root "MaaSilverPalace.exe"
    if (Test-Path -LiteralPath $exe) {
        Write-Host "Launching MaaSilverPalace.exe..."
        Start-Process -FilePath $exe -WorkingDirectory $Root
    }
}
