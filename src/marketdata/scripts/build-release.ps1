[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string] $OutputDir,
    [string] $Version = 'dev',
    [string] $Commit,
    [string] $InstallTo,
    [switch] $VerifyOnly
)

$ErrorActionPreference = 'Stop'
$moduleDir = Split-Path -Parent $PSScriptRoot
$releaseDir = [IO.Path]::GetFullPath($OutputDir)
$binaryName = 'guanlan-data.exe'

function Get-ReleaseHash([string] $Path) {
    $stream = [IO.File]::OpenRead($Path)
    $sha256 = [Security.Cryptography.SHA256]::Create()
    try {
        return [BitConverter]::ToString($sha256.ComputeHash($stream)).Replace('-', '').ToLowerInvariant()
    } finally {
        $sha256.Dispose()
        $stream.Dispose()
    }
}

function Confirm-ReleaseHash([string] $Directory) {
    $checksums = (Get-Content -LiteralPath (Join-Path $Directory 'SHA256SUMS') -Raw).Trim()
    if ($checksums -notmatch '^(?<hash>[0-9a-fA-F]{64})  guanlan-data\.exe$') {
        throw 'Invalid SHA256SUMS entry for guanlan-data.exe'
    }
    $expected = $Matches.hash
    $actual = Get-ReleaseHash (Join-Path $Directory $binaryName)
    if ($actual -ne $expected) {
        throw "SHA256 mismatch for guanlan-data.exe in $Directory"
    }
    return $expected
}

if (!$VerifyOnly) {
    if (!$Commit) {
        $Commit = & git -C $moduleDir rev-parse HEAD
        if ($LASTEXITCODE -ne 0) { throw 'Could not determine the source commit' }
    }
    if ($Commit -notmatch '^[0-9a-fA-F]{7,64}$' -or $Version -notmatch '^[0-9a-zA-Z][0-9a-zA-Z.+-]*$') {
        throw 'Invalid release version or commit'
    }
    $buildTime = [DateTimeOffset]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ')
    $env:GOTOOLCHAIN = 'local'
    $env:GOWORK = 'off'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'
    $null = New-Item -ItemType Directory -Force -Path $releaseDir
    $stage = Join-Path $releaseDir ('.build-' + [guid]::NewGuid().ToString('N'))
    $null = New-Item -ItemType Directory -Path $stage
    $binary = Join-Path $stage $binaryName
    try {
        $linkerFlags = "-X main.buildVersion=$Version -X main.buildCommit=$Commit -X main.buildTime=$buildTime"
        & go -C $moduleDir build -mod=readonly -trimpath -ldflags $linkerFlags -o $binary ./cmd/guanlan-data
        if ($LASTEXITCODE -ne 0) { throw 'guanlan-data release compilation failed' }
        $versionLine = & $binary version
        if ($LASTEXITCODE -ne 0 -or $versionLine -notmatch '^guanlan-data (?<version>\S+) \(commit (?<commit>\S+), built (?<time>\S+), protocol (?<protocol>.+), schema_version (?<schema>\d+)\)$') {
            throw 'guanlan-data did not report the release metadata'
        }
        if ($Matches.version -cne $Version -or $Matches.commit -cne $Commit -or $Matches.time -cne $buildTime) {
            throw 'guanlan-data build metadata differs from the requested release'
        }
        $manifest = [ordered]@{
            version = $Version
            commit = $Commit
            build_time = $buildTime
            protocol = $Matches.protocol
            schema_version = [int]$Matches.schema
            os = 'windows'
            arch = 'amd64'
        }
        $checksum = Get-ReleaseHash $binary
        [IO.File]::WriteAllText((Join-Path $stage 'SHA256SUMS'), "$checksum  $binaryName`n")
        [IO.File]::WriteAllText((Join-Path $stage 'release.json'), (($manifest | ConvertTo-Json) + "`n"))
        foreach ($name in @($binaryName, 'SHA256SUMS', 'release.json')) {
            Move-Item -Force -LiteralPath (Join-Path $stage $name) -Destination (Join-Path $releaseDir $name)
        }
    } finally {
        foreach ($name in @($binaryName, 'SHA256SUMS', 'release.json')) {
            $file = Join-Path $stage $name
            if (Test-Path -LiteralPath $file) { Remove-Item -LiteralPath $file }
        }
        Remove-Item -LiteralPath $stage
    }
}

$verifiedHash = Confirm-ReleaseHash $releaseDir
if ($InstallTo) {
    $destination = [IO.Path]::GetFullPath($InstallTo)
    $null = New-Item -ItemType Directory -Force -Path (Split-Path -Parent $destination)
    Copy-Item -Force -LiteralPath (Join-Path $releaseDir $binaryName) -Destination $destination
    $destinationHash = Get-ReleaseHash $destination
    if ($destinationHash -ne $verifiedHash) {
        throw "SHA256 mismatch after copying guanlan-data.exe to $destination"
    }
}
Write-Output "SHA256 verified: $verifiedHash  $binaryName"
