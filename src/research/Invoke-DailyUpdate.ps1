[CmdletBinding()]
param(
    [string]$Root,
    [string]$Start = '2026-11-14',
    [string]$Through,
    [string]$Python,
    # 不能叫 $Db：PowerShell 的公共参数 -Debug 有别名 db，同名参数会让整份脚本在绑定时直接报错
    [string]$Database
)

$ErrorActionPreference = 'Stop'
$project = (Resolve-Path -LiteralPath "$PSScriptRoot/../..").ProviderPath
if (-not $Root) { $Root = Join-Path $project 'output/research/daily-updates-production' }
$Root = [IO.Path]::GetFullPath($Root)
if (-not $Python) { $Python = Join-Path $project 'src/research/.venv/Scripts/python.exe' }
$Python = (Resolve-Path -LiteralPath $Python).ProviderPath
$updater = (Resolve-Path -LiteralPath "$PSScriptRoot/replay/daily_update.py").ProviderPath
if (-not $Database) { $Database = Join-Path (Split-Path $project -Parent) '2026-11_market-archive/assets/market_archive/market.sqlite' }
$db = (Resolve-Path -LiteralPath $Database).ProviderPath
$tz = [TimeZoneInfo]::FindSystemTimeZoneById('China Standard Time')
$now = [TimeZoneInfo]::ConvertTimeFromUtc([DateTime]::UtcNow, $tz)
if (-not $Through) {
    $throughDate = $now.Date
    if ($now.TimeOfDay -lt [TimeSpan]::Parse('15:40')) {
        $throughDate = $throughDate.AddDays(-1)
    }
    $Through = $throughDate.ToString('yyyy-MM-dd')
}
New-Item -ItemType Directory -Path $Root -Force | Out-Null
$receiptPath = Join-Path $Root 'last-job.json'
$logPath = Join-Path $Root 'job.log'
$mutex = New-Object System.Threading.Mutex($false, 'Local\GuanlanResearchDailyUpdate')
$owned = $false
$started = $now.ToString('o')
$exitCode = 1
try {
    $owned = $mutex.WaitOne(0)
    if (-not $owned) {
        Write-Output '{"status":"already_running"}'
        exit 0
    }
    & $Python -B -X utf8 $updater --root $Root --db $db --start $Start --through $Through 2>&1 |
        Out-File -LiteralPath $logPath -Encoding utf8 -Append
    $exitCode = $LASTEXITCODE
    # 指数日线单独落库（失败不影响股票日更的回执）：给 sh_index_pct 与沪深同口径成交额提供 250+ 日逐日历史
    $indexScript = (Resolve-Path -LiteralPath "$PSScriptRoot/replay/index_daily.py").ProviderPath
    $indexDb = Join-Path $project 'output/research/index-daily.sqlite'
    & $Python -B -X utf8 $indexScript --db $indexDb --days 550 2>&1 |
        Out-File -LiteralPath $logPath -Encoding utf8 -Append
    # 全市场广度日更落库（从 TickFlow 日线增量写入 260 日窗口，补齐涨跌平、中位数与成交额，避免归档停档）
    $breadthScript = (Resolve-Path -LiteralPath "$PSScriptRoot/replay/breadth_daily.py").ProviderPath
    $breadthDb = Join-Path (Split-Path $project -Parent) '2026-11_market-archive/assets/breadth/market.sqlite'
    & $Python -B -X utf8 $breadthScript --project $project --archive $breadthDb --updates-root $Root 2>&1 |
        Out-File -LiteralPath $logPath -Encoding utf8 -Append
} catch {
    $exitCode = 1
    $_ | Out-File -LiteralPath $logPath -Encoding utf8 -Append
} finally {
    $finished = [TimeZoneInfo]::ConvertTimeFromUtc([DateTime]::UtcNow, $tz).ToString('o')
    $manifest = Join-Path $Root 'manifest.json'
    $manifestHash = $null
    if (Test-Path -LiteralPath $manifest) {
        $manifestHash = (Get-FileHash -LiteralPath $manifest -Algorithm SHA256).Hash.ToLowerInvariant()
    }
    $receipt = [pscustomobject]@{
        status = $(if ($exitCode -eq 0) {'ok'} else {'failed'})
        start = $Start
        through = $Through
        started_at = $started
        finished_at = $finished
        exit_code = $exitCode
        manifest_sha256 = $manifestHash
    } | ConvertTo-Json -Compress
    $temporary = $receiptPath + '.' + $PID + '.tmp'
    [IO.File]::WriteAllText($temporary, $receipt + [Environment]::NewLine, (New-Object Text.UTF8Encoding($false)))
    [IO.File]::Copy($temporary, $receiptPath, $true)
    Remove-Item -LiteralPath $temporary -Force
    if ($owned) { $mutex.ReleaseMutex() }
    $mutex.Dispose()
}
Write-Output $receipt
exit $exitCode
