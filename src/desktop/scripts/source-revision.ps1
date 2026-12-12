[CmdletBinding()]
param(
    [switch]$Detailed,
    [switch]$CheckProdAncestor,
    [switch]$AllowBehindProd,
    [string]$ProjectDir = ''
)

$ErrorActionPreference = 'Stop'
if ([string]::IsNullOrWhiteSpace($ProjectDir)) {
    $project = (Resolve-Path -LiteralPath "$PSScriptRoot/../../..").ProviderPath
} else {
    $project = (Resolve-Path -LiteralPath $ProjectDir).ProviderPath
}

function Invoke-GitRaw {
    param([Parameter(Mandatory)][string]$Arguments)
    $start = New-Object System.Diagnostics.ProcessStartInfo
    $start.FileName = 'git'
    $start.Arguments = $Arguments
    $start.WorkingDirectory = $project
    $start.UseShellExecute = $false
    $start.RedirectStandardOutput = $true
    $start.RedirectStandardError = $true
    $start.StandardOutputEncoding = New-Object System.Text.UTF8Encoding($false)
    $process = [System.Diagnostics.Process]::Start($start)
    $stdout = $process.StandardOutput.ReadToEnd()
    $stderr = $process.StandardError.ReadToEnd()
    $process.WaitForExit()
    return [pscustomobject]@{
        ExitCode = $process.ExitCode
        StdOut   = $stdout
        StdErr   = $stderr
    }
}

function Invoke-Git {
    param([Parameter(Mandatory)][string]$Arguments)
    $res = Invoke-GitRaw $Arguments
    if ($res.ExitCode -ne 0) {
        throw "git $Arguments failed: $($res.StdErr)"
    }
    return $res.StdOut
}

function Get-InstalledOfficialCommit {
    $commonDir = (Invoke-Git 'rev-parse --git-common-dir').Trim()
    if (-not [IO.Path]::IsPathRooted($commonDir)) {
        $commonDir = [IO.Path]::GetFullPath((Join-Path $project $commonDir))
    }
    $mainRoot = Split-Path -Parent $commonDir
    $pidFile = Join-Path $mainRoot 'output\desktop\logs\run.pid'
    if (Test-Path -LiteralPath $pidFile) {
        $pidText = [IO.File]::ReadAllText($pidFile, [System.Text.Encoding]::UTF8)
        if ($pidText -match '\bcommit=([0-9a-fA-F]{7,40})(?:-[0-9a-fA-F]+)?\b') {
            return [pscustomobject]@{ Commit = $Matches[1].ToLowerInvariant(); Source = $pidFile }
        }
    }
    $infoLog = Join-Path $mainRoot 'output\desktop\logs\info.log'
    if (Test-Path -LiteralPath $infoLog) {
        $tail = Get-Content -LiteralPath $infoLog -Tail 300 -ErrorAction SilentlyContinue
        for ($i = $tail.Count - 1; $i -ge 0; $i--) {
            if ($tail[$i] -match '\bcommit:\s*([0-9a-fA-F]{7,40})-[0-9a-fA-F]+\b') {
                return [pscustomobject]@{ Commit = $Matches[1].ToLowerInvariant(); Source = $infoLog }
            }
        }
    }
    return $null
}

function Assert-ProdAncestor {
    param([Parameter(Mandatory)][string]$HeadCommit)
    $prod = Get-InstalledOfficialCommit
    if ($null -eq $prod) {
        return
    }
    $exists = Invoke-GitRaw "cat-file -e $($prod.Commit)^{commit}"
    if ($exists.ExitCode -ne 0) {
        return
    }
    $anc = Invoke-GitRaw "merge-base --is-ancestor $($prod.Commit) HEAD"
    if ($anc.ExitCode -eq 0) {
        return
    }
    $missingCount = (Invoke-Git "rev-list --count HEAD..$($prod.Commit)").Trim()
    $missingLog = (Invoke-Git "log --oneline -n 8 HEAD..$($prod.Commit)").Trim()
    $uiFiles = @((Invoke-Git "diff --name-only HEAD..$($prod.Commit) -- src/desktop/frontend-react/").Split("`n") | Where-Object { $_.Trim() -ne '' })
    $msg = @(
        "ERROR: Candidate build blocked — HEAD ($HeadCommit) does NOT contain installed official release commit $($prod.Commit)."
        "  Official source : $($prod.Source)"
        "  Missing commits : $missingCount commit(s) (touches $($uiFiles.Count) frontend-react file(s); building here would roll back official UI/features!)"
        "  Recent missing  :"
        ($missingLog -split "`r?`n" | ForEach-Object { "    $_" })
        "  Fix             : Merge/rebase $($prod.Commit) into this branch, or create candidate worktree from $($prod.Commit)."
        "  Override        : Pass /allow-behind-prod only for intentional bisect."
    ) -join [Environment]::NewLine
    [Console]::Error.WriteLine($msg)
    exit 1
}

function ConvertFrom-GitPath {
    param([Parameter(Mandatory)][string]$Path,
        [Parameter(Mandatory)][System.Text.Encoding]$Encoding)
    if (-not $Path.StartsWith('"')) {
        return $Path
    }
    $text = $Path.Substring(1, $Path.Length - 2)
    $bytes = New-Object System.Collections.Generic.List[byte]
    for ($i = 0; $i -lt $text.Length; $i++) {
        if ($text[$i] -ne '\') {
            $bytes.Add([byte][char]$text[$i])
            continue
        }
        $i++
        $escaped = $text[$i]
        if ($escaped -ge '0' -and $escaped -le '7') {
            $value = 0
            $count = 0
            while ($count -lt 3 -and $i -lt $text.Length -and $text[$i] -ge '0' -and $text[$i] -le '7') {
                $value = $value * 8 + ([int][char]$text[$i] - [int][char]'0')
                $i++
                $count++
            }
            $i--
            $bytes.Add([byte]$value)
            continue
        }
        switch ($escaped) {
            't' {$bytes.Add(9)}
            'n' {$bytes.Add(10)}
            'r' {$bytes.Add(13)}
            'b' {$bytes.Add(8)}
            'f' {$bytes.Add(12)}
            'v' {$bytes.Add(11)}
            default {$bytes.Add([byte][char]$escaped)}
        }
    }
    return $Encoding.GetString($bytes.ToArray())
}

$utf8 = New-Object System.Text.UTF8Encoding($false)
$head = (Invoke-Git 'rev-parse --short HEAD').Trim()
if ($head -notmatch '^[0-9a-fA-F]{7,40}$') {
    throw "Invalid Git HEAD: $head"
}
if ($CheckProdAncestor) {
    if (-not $AllowBehindProd) {
        Assert-ProdAncestor -HeadCommit $head.ToLowerInvariant()
    }
    exit 0
}
$listed = @(& git -C $project ls-files --cached --others --exclude-standard -- src/desktop src/marketdata src/research)
if ($LASTEXITCODE -ne 0) {
    throw 'git ls-files failed'
}
$files = @($listed | Where-Object { $_ } | ForEach-Object {
    ConvertFrom-GitPath -Path $_ -Encoding $utf8
})
if ($files.Count -eq 0) {
    throw 'No source files found'
}
[System.Array]::Sort($files, [System.StringComparer]::Ordinal)

$sha = [System.Security.Cryptography.SHA256]::Create()
$buffer = New-Object byte[] 0
try {
    foreach ($relative in $files) {
        if ([IO.Path]::IsPathRooted($relative) -or $relative.Contains('../') -or $relative.Contains('..\')) {
            throw "Unsafe source path: $relative"
        }
        $path = [IO.Path]::GetFullPath((Join-Path $project $relative))
        if (-not $path.StartsWith($project + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase)) {
            throw "Source path escaped project: $relative"
        }
        $name = $utf8.GetBytes($relative.Replace('\', '/'))
        $content = [IO.File]::ReadAllBytes($path)
        $length = [BitConverter]::GetBytes([UInt64]$content.Length)
        if ([BitConverter]::IsLittleEndian) {
            [Array]::Reverse($length)
        }
        [void]$sha.TransformBlock($name, 0, $name.Length, $null, 0)
        [void]$sha.TransformBlock($length, 0, $length.Length, $null, 0)
        if ($content.Length -gt 0) {
            [void]$sha.TransformBlock($content, 0, $content.Length, $null, 0)
        }
    }
    [void]$sha.TransformFinalBlock($buffer, 0, 0)
    $sourceHash = ([BitConverter]::ToString($sha.Hash)).Replace('-', '').ToLowerInvariant()
} finally {
    $sha.Dispose()
}
$revision = $head.ToLowerInvariant() + '-' + $sourceHash.Substring(0, 12)
if ($Detailed) {
    [pscustomobject]@{
        head = $head.ToLowerInvariant()
        source_sha256 = $sourceHash
        file_count = $files.Count
        revision = $revision
    } | ConvertTo-Json -Compress
} else {
    Write-Output $revision
}
