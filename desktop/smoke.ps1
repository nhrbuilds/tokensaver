# Run in a fresh PowerShell process on a Windows test machine with WebView2.
$ErrorActionPreference = "Stop"
$work = New-Item -ItemType Directory -Path (Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid()))
Push-Location (Split-Path $PSScriptRoot)
try {
    python desktop/prepare.py
    if ($LASTEXITCODE) { throw "Tour asset preparation failed" }
    $env:CGO_ENABLED = "0"
    go -C desktop build -tags "desktop,production,desktopsmoke" -o "$work\tokensaver.exe" .
    if ($LASTEXITCODE) { throw "Desktop build failed" }

    $env:USERPROFILE = (New-Item -ItemType Directory "$work\home").FullName
    $env:APPDATA = (New-Item -ItemType Directory "$work\appdata").FullName
    $env:LOCALAPPDATA = (New-Item -ItemType Directory "$work\local").FullName
    $env:CODEX_HOME = "$work\codex"
    $env:SMOKE_PROJECT = (New-Item -ItemType Directory "$work\project").FullName
    $env:SMOKE_OTHER = (New-Item -ItemType Directory "$work\other").FullName
    $env:TOKENSAVER_ANALYTICS = "on"
    [IO.File]::WriteAllText("$work\project\go.mod", "module example`n`ngo 1.26.0`n")
    [IO.File]::WriteAllText("$work\other\go.mod", "module other`n`ngo 1.26.0`n")
    $app = Start-Process "$work\tokensaver.exe" -PassThru -RedirectStandardOutput "$work\run.log"
    if (!$app.WaitForExit(60000)) {
        $app.Kill()
        throw "Desktop smoke test timed out"
    }
    $log = Get-Content "$work\run.log"
    Write-Output $log
    if ($app.ExitCode -ne 0 -or $log -notcontains "Desktop smoke: PASS") {
        throw "Desktop smoke test failed"
    }
} finally {
    Pop-Location
    Remove-Item -LiteralPath $work.FullName -Recurse -Force -ErrorAction SilentlyContinue
}
