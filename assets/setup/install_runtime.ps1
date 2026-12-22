param(
    [switch]$NoLaunch,
    [switch]$Repair,
    [switch]$NoMirror,
    [switch]$NoCache
)

$ErrorActionPreference = "Stop"
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$OutputEncoding = [System.Text.UTF8Encoding]::new($false)
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$IsRedirected = [Console]::IsOutputRedirected
if ($IsRedirected) {
    $env:NO_COLOR = "1"
}

$Root = Split-Path -Parent $PSScriptRoot
$ReadyMarker = Join-Path $PSScriptRoot ".runtime_ready"
Remove-Item -LiteralPath $ReadyMarker -Force -ErrorAction SilentlyContinue

$Uv = Join-Path $Root "bin\uv.exe"
if (-not (Test-Path -LiteralPath $Uv)) {
    throw "Missing bundled uv binary: $Uv"
}

$UseSharedCache = (-not $NoCache) -and ($env:MAASP_DISABLE_SHARED_CACHE -ne "1") -and [bool]$env:LOCALAPPDATA
if ($UseSharedCache) {
    $SharedCache = Join-Path $env:LOCALAPPDATA "MaaSilverPalace\cache"
    $env:UV_PYTHON_INSTALL_DIR = Join-Path $SharedCache "python"
    $env:UV_CACHE_DIR = Join-Path $SharedCache "uv"
    $OcrCacheDir = Join-Path $SharedCache "ocr"
} else {
    $env:UV_PYTHON_INSTALL_DIR = Join-Path $Root ".python"
    $env:UV_CACHE_DIR = Join-Path $Root ".uv-cache"
    $OcrCacheDir = ""
}
$env:UV_PYTHON_PREFERENCE = "only-managed"
$env:UV_PROJECT_ENVIRONMENT = Join-Path $Root ".venv"
$env:UV_LINK_MODE = "copy"
$env:UV_HTTP_TIMEOUT = "30"
$env:PYTHONUTF8 = "1"

function Sort-MirrorsByLatency {
    param(
        [string[]]$Urls,
        [int]$TimeoutMs = 2500
    )
    $nonEmpty = @($Urls | Where-Object { -not [string]::IsNullOrEmpty($_) })
    $emptyTail = @($Urls | Where-Object { [string]::IsNullOrEmpty($_) })
    if ($nonEmpty.Count -le 1) {
        return $Urls
    }
    try {
        Add-Type -AssemblyName System.Net.Http -ErrorAction Stop
        $handler = [System.Net.Http.HttpClientHandler]::new()
        $handler.AllowAutoRedirect = $true
        $client = [System.Net.Http.HttpClient]::new($handler)
        $client.Timeout = [TimeSpan]::FromMilliseconds($TimeoutMs)
        $client.DefaultRequestHeaders.UserAgent.ParseAdd("MaaSilverPalace-Setup/1.0")
        try {
            $probes = @()
            foreach ($u in $nonEmpty) {
                $sw = [System.Diagnostics.Stopwatch]::StartNew()
                $req = [System.Net.Http.HttpRequestMessage]::new([System.Net.Http.HttpMethod]::Head, $u)
                $task = $client.SendAsync($req, [System.Net.Http.HttpCompletionOption]::ResponseHeadersRead)
                $probes += [pscustomobject]@{ Url = $u; Task = $task; Watch = $sw }
            }
            $allTasks = [System.Threading.Tasks.Task[]]@($probes | ForEach-Object { $_.Task })
            try {
                [void][System.Threading.Tasks.Task]::WaitAll($allTasks, $TimeoutMs + 400)
            } catch {
            }
            $fast = @()
            $slow = @()
            foreach ($p in $probes) {
                $p.Watch.Stop()
                $reachable = $false
                if ($p.Task.Status -eq [System.Threading.Tasks.TaskStatus]::RanToCompletion) {
                    $code = [int]$p.Task.Result.StatusCode
                    if (($code -ge 200 -and $code -lt 400) -or $code -eq 405) {
                        $reachable = $true
                    }
                    $p.Task.Result.Dispose()
                }
                if ($reachable) {
                    $fast += [pscustomobject]@{ Url = $p.Url; Ms = $p.Watch.ElapsedMilliseconds }
                } else {
                    $slow += $p.Url
                }
            }
            $orderedFast = @($fast | Sort-Object Ms | ForEach-Object { $_.Url })
            return @($orderedFast + $slow + $emptyTail)
        } finally {
            $client.Dispose()
            $handler.Dispose()
        }
    } catch {
        return $Urls
    }
}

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
        Write-Host "[1/5] Python 3.14 already ready (cached)."
        return
    }
    $mirrors = if ($NoMirror) {
        @("")
    } else {
        Sort-MirrorsByLatency @(
            "https://registry.npmmirror.com/-/binary/python-build-standalone/",
            "https://mirrors.nju.edu.cn/github-release/astral-sh/python-build-standalone/",
            ""
        )
    }
    foreach ($mirror in $mirrors) {
        $trimmed = $mirror.TrimEnd("/")
        if ($trimmed) {
            Write-Host "[1/5] Installing Python 3.14 via mirror: $trimmed"
            $env:UV_PYTHON_INSTALL_MIRROR = $trimmed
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
        Sort-MirrorsByLatency @(
            "https://mirrors.aliyun.com/pypi/simple/",
            "https://mirrors.cloud.tencent.com/pypi/simple/",
            "https://pypi.tuna.tsinghua.edu.cn/simple/",
            "https://mirrors.ustc.edu.cn/pypi/web/simple/",
            "https://repo.huaweicloud.com/repository/pypi/simple/",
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

$OcrWorkerScript = {
    param(
        [string]$RootDir,
        [string]$SetupDir,
        [string]$CacheDir,
        [bool]$RepairMode,
        [bool]$NoMirrorMode,
        [bool]$RedirectedMode
    )
    $ErrorActionPreference = "Stop"
    [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

    function Get-Sha256Lower {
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

    function Order-OcrMirrors {
        param([string[]]$Urls)
        if ($Urls.Count -le 1) { return $Urls }
        try {
            Add-Type -AssemblyName System.Net.Http -ErrorAction Stop
            $handler = [System.Net.Http.HttpClientHandler]::new()
            $handler.AllowAutoRedirect = $true
            $client = [System.Net.Http.HttpClient]::new($handler)
            $client.Timeout = [TimeSpan]::FromMilliseconds(2500)
            $client.DefaultRequestHeaders.UserAgent.ParseAdd("MaaSilverPalace-Setup/1.0")
            try {
                $probes = @()
                foreach ($u in $Urls) {
                    $sw = [System.Diagnostics.Stopwatch]::StartNew()
                    $req = [System.Net.Http.HttpRequestMessage]::new([System.Net.Http.HttpMethod]::Head, $u)
                    $task = $client.SendAsync($req, [System.Net.Http.HttpCompletionOption]::ResponseHeadersRead)
                    $probes += [pscustomobject]@{ Url = $u; Task = $task; Watch = $sw }
                }
                $allTasks = [System.Threading.Tasks.Task[]]@($probes | ForEach-Object { $_.Task })
                try { [void][System.Threading.Tasks.Task]::WaitAll($allTasks, 2900) } catch {}
                $fast = @()
                $slow = @()
                foreach ($p in $probes) {
                    $p.Watch.Stop()
                    $ok = $false
                    if ($p.Task.Status -eq [System.Threading.Tasks.TaskStatus]::RanToCompletion) {
                        $code = [int]$p.Task.Result.StatusCode
                        if (($code -ge 200 -and $code -lt 400) -or $code -eq 405) { $ok = $true }
                        $p.Task.Result.Dispose()
                    }
                    if ($ok) { $fast += [pscustomobject]@{ Url = $p.Url; Ms = $p.Watch.ElapsedMilliseconds } }
                    else { $slow += $p.Url }
                }
                return @(@($fast | Sort-Object Ms | ForEach-Object { $_.Url }) + $slow)
            } finally {
                $client.Dispose()
                $handler.Dispose()
            }
        } catch {
            return $Urls
        }
    }

    $manifestPath = Join-Path $SetupDir "ocr_manifest.json"
    if (-not (Test-Path -LiteralPath $manifestPath)) {
        throw "Missing OCR manifest: $manifestPath"
    }
    $manifest = Get-Content -LiteralPath $manifestPath -Raw -Encoding UTF8 | ConvertFrom-Json
    $targetDir = Join-Path $RootDir "resource\base\model\ocr"
    New-Item -ItemType Directory -Force -Path $targetDir | Out-Null
    if ($CacheDir) {
        New-Item -ItemType Directory -Force -Path $CacheDir | Out-Null
    }
    $curl = Get-Command "curl.exe" -ErrorAction SilentlyContinue

    foreach ($entry in $manifest.files) {
        $target = Join-Path $targetDir $entry.name
        $expectedHash = ([string]$entry.sha256).ToLowerInvariant()
        if ((-not $RepairMode) -and (Test-Path -LiteralPath $target) -and ((Get-Sha256Lower -Path $target) -eq $expectedHash)) {
            Write-Output "[4/5] OCR model verified: $($entry.name)"
            continue
        }

        if ($CacheDir) {
            $cached = Join-Path $CacheDir ("{0}_{1}" -f $expectedHash, $entry.name)
            if ((Test-Path -LiteralPath $cached) -and ((Get-Sha256Lower -Path $cached) -eq $expectedHash)) {
                Copy-Item -LiteralPath $cached -Destination $target -Force
                Write-Output "[4/5] OCR model restored from local cache: $($entry.name)"
                continue
            }
        }

        $urls = @($entry.urls)
        if ($NoMirrorMode) {
            $official = @($urls | Where-Object { $_ -like "https://raw.githubusercontent.com/*" })
            $rest = @($urls | Where-Object { $_ -notlike "https://raw.githubusercontent.com/*" })
            $urls = @($official + $rest)
        } else {
            $urls = Order-OcrMirrors $urls
        }

        $part = "$target.part"
        $downloaded = $false
        foreach ($url in $urls) {
            if (Test-Path -LiteralPath $part) {
                Remove-Item -LiteralPath $part -Force -ErrorAction SilentlyContinue
            }
            Write-Output "[4/5] Downloading $($entry.name) from: $url"
            $ok = $false
            if ($curl) {
                $curlArgs = if ($RedirectedMode) {
                    @("-fLsS", "--no-progress-meter", "--connect-timeout", "6", "--speed-limit", "65536", "--speed-time", "8", "--max-time", "180", "--retry", "0", "-o", $part, $url)
                } else {
                    @("-fL", "--progress-bar", "--connect-timeout", "6", "--speed-limit", "65536", "--speed-time", "8", "--max-time", "180", "--retry", "0", "-o", $part, $url)
                }
                $ErrorActionPreference = "Continue"
                & $curl.Source @curlArgs
                $ok = ($LASTEXITCODE -eq 0)
                $ErrorActionPreference = "Stop"
            } else {
                try {
                    Invoke-WebRequest -Uri $url -OutFile $part -TimeoutSec 180 -UseBasicParsing
                    $ok = $true
                } catch {
                    $ok = $false
                }
            }
            if (-not $ok -or -not (Test-Path -LiteralPath $part)) {
                Write-Output "[4/5] Slow/failed mirror skipped: $url"
                Remove-Item -LiteralPath $part -Force -ErrorAction SilentlyContinue
                continue
            }
            $actualHash = Get-Sha256Lower -Path $part
            if ($actualHash -ne $expectedHash) {
                Write-Output "[4/5] SHA-256 mismatch from $url, trying next mirror..."
                Remove-Item -LiteralPath $part -Force -ErrorAction SilentlyContinue
                continue
            }
            Move-Item -LiteralPath $part -Destination $target -Force
            if ($CacheDir) {
                $cached = Join-Path $CacheDir ("{0}_{1}" -f $expectedHash, $entry.name)
                Copy-Item -LiteralPath $target -Destination $cached -Force -ErrorAction SilentlyContinue
            }
            Write-Output "[4/5] Verified $($entry.name) ($expectedHash)."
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
if ($UseSharedCache) {
    Write-Host "Shared verified cache: $SharedCache"
}

$ocrPs = [PowerShell]::Create()
$ocrAsync = $null
try {
    [void]$ocrPs.AddScript($OcrWorkerScript.ToString()).AddArgument($Root).AddArgument($PSScriptRoot).AddArgument($OcrCacheDir).AddArgument([bool]$Repair).AddArgument([bool]$NoMirror).AddArgument([bool]$IsRedirected)
    $ocrAsync = $ocrPs.BeginInvoke()

    Install-ManagedPython
    Install-Dependencies
    Sync-MaafwBinaries

    Write-Host "[4/5] Waiting for parallel OCR model download..."
    $ocrLines = $ocrPs.EndInvoke($ocrAsync)
    foreach ($line in $ocrLines) {
        if ($line) { Write-Host $line }
    }
    if ($ocrPs.HadErrors) {
        $errMsg = ($ocrPs.Streams.Error | ForEach-Object { $_.ToString() }) -join "; "
        throw "OCR model setup failed: $errMsg"
    }
} finally {
    if ($ocrPs) {
        try {
            if ($ocrAsync -and (-not $ocrAsync.IsCompleted)) {
                $ocrPs.Stop()
            }
        } catch {}
        $ocrPs.Dispose()
    }
}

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

$localCacheDir = Join-Path $Root ".uv-cache"
if (Test-Path -LiteralPath $localCacheDir) {
    Remove-Item -LiteralPath $localCacheDir -Recurse -Force -ErrorAction SilentlyContinue
}

$buildVersion = ""
$buildCommit = ""
$buildInfoPath = Join-Path $Root "BUILD_INFO.json"
if (Test-Path -LiteralPath $buildInfoPath) {
    $buildInfo = Get-Content -LiteralPath $buildInfoPath -Raw -Encoding UTF8 | ConvertFrom-Json
    $buildVersion = [string]$buildInfo.version
    $buildCommit = [string]$buildInfo.commit
}
$markerJson = @{
    version = $buildVersion
    commit = $buildCommit
    completed_at = [DateTimeOffset]::UtcNow.ToString("o")
} | ConvertTo-Json -Depth 2
[System.IO.File]::WriteAllText($ReadyMarker, $markerJson + "`n", [System.Text.UTF8Encoding]::new($false))

Write-Host "=== Setup complete ==="
if (-not $NoLaunch) {
    $exe = Join-Path $Root "MaaSilverPalace.exe"
    if (Test-Path -LiteralPath $exe) {
        Write-Host "Launching MaaSilverPalace.exe..."
        Start-Process -FilePath $exe -WorkingDirectory $Root
    }
}
