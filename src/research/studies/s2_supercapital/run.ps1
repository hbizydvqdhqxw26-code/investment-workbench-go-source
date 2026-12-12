param(
    [string]$SharedRoot = 'D:\workspace\projects\2026-11_guanlan',
    [string]$Output = 'output\research\s2-supercapital-study',
    [string]$Stage = 'all'
)
$ErrorActionPreference = 'Stop'
$researchVenv = Join-Path $SharedRoot 'src\research\.venv'
$researchPython = Join-Path $researchVenv 'Scripts\python.exe'
$env:PYTHONDONTWRITEBYTECODE = '1'
& $researchPython --version
if ($LASTEXITCODE -ne 0) {
    $cfgHome = Get-Content (Join-Path $researchVenv 'pyvenv.cfg') | Where-Object { $_ -match '^home = ' }
    $researchPython = Join-Path ($cfgHome -replace '^home = ', '') 'python.exe'
    $env:PYTHONPATH = Join-Path $researchVenv 'Lib\site-packages'
    Write-Output 'Using the original venv base interpreter and original site-packages (launcher failed).'
}
& $researchPython -B -u -X utf8 -c "import sys,unittest; suite=unittest.defaultTestLoader.discover(sys.argv[1],pattern='test_*.py'); result=unittest.TextTestRunner(stream=sys.stdout,verbosity=1).run(suite); sys.exit(not result.wasSuccessful())" $PSScriptRoot
if ($LASTEXITCODE -ne 0) { throw 'Study tests failed' }
& $researchPython -B -u -X utf8 (Join-Path $PSScriptRoot 'study.py') --shared-root $SharedRoot --output $Output --stage $Stage
if ($LASTEXITCODE -ne 0) { throw 'Study failed' }
exit 0
