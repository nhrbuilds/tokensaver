# Run on a clean, disposable Windows CI runner only.
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') {
    throw 'Installer lifecycle checks require a GitHub-hosted runner.'
}

$package = Get-Item dist/*_windows_amd64.msi
$portable = Get-Item dist/*_windows_amd64.exe
$previous = Get-Item build/previous.msi
$target = Join-Path $env:LOCALAPPDATA 'Programs\TokenSaver'
$exe = Join-Path $target 'tokensaver.exe'
$menu = Join-Path ([Environment]::GetFolderPath('Programs')) 'TokenSaver.lnk'
$desktop = Join-Path ([Environment]::GetFolderPath('DesktopDirectory')) 'TokenSaver.lnk'
$startup = Join-Path ([Environment]::GetFolderPath('Startup')) 'TokenSaver Tray.lnk'
$before = [Environment]::GetEnvironmentVariable('Path', 'User')
$keep = Join-Path $env:USERPROFILE '.tokensaver\installer-test.txt'
foreach ($file in @($target, $menu, $desktop, $startup, $keep)) {
    if (Test-Path $file) { throw "Unexpected existing file $file" }
}

function Invoke-Package([string]$Name, $File, [string]$Action = '/i', [string]$Options = '', [int]$Expected = 0) {
    $log = Join-Path $env:RUNNER_TEMP "$Name.log"
    $arguments = "$Action `"$($File.FullName)`" /qn /norestart /l*v `"$log`" $Options"
    $process = Start-Process msiexec.exe -ArgumentList $arguments -Wait -PassThru
    if ($process.ExitCode -ne $Expected) {
        Select-String -Path $log -Pattern 'Return value 3|Error [0-9]+' -Context 3,0
        throw "$Name returned $($process.ExitCode), expected $Expected"
    }
}

function Assert-Installed {
    if ((Get-FileHash $exe).Hash -ne (Get-FileHash $portable.FullName).Hash) {
        throw 'Installed executable differs from the portable release'
    }
    $version = & $exe version
    if ($LASTEXITCODE -or $package.BaseName -ne "tokensaver-desktop_$($version -replace '^tokensaver ', '')_windows_amd64") {
        throw "Unexpected installed CLI version $version"
    }
    $entries = [Environment]::GetEnvironmentVariable('Path', 'User') -split ';'
    if (@($entries | Where-Object { $_.TrimEnd('\') -eq $target }).Count -ne 1) {
        throw 'Expected a single user PATH entry'
    }
    foreach ($name in @('LICENSE', 'THIRD_PARTY.txt', 'licenses\go-x.txt')) {
        if (!(Test-Path (Join-Path $target $name))) { throw "Missing $name" }
    }
    $shell = New-Object -ComObject WScript.Shell
    foreach ($file in @($menu, $desktop, $startup)) {
        $link = $shell.CreateShortcut($file)
        if ($link.TargetPath -ne $exe) { throw "Invalid shortcut $file" }
        if ($file -eq $startup -and $link.Arguments -ne 'tray') { throw 'Unexpected startup action' }
    }
}

New-Item -ItemType File -Force -Path $keep -Value 'retain' | Out-Null
Invoke-Package 'default' $package
if (!(Test-Path $menu) -or (Test-Path $desktop) -or (Test-Path $startup)) {
    throw 'Unexpected default shortcuts'
}
Invoke-Package 'remove-default' $package '/x'
Invoke-Package 'old' $previous '/i' 'DESKTOPSHORTCUT=1 STARTTRAY=1'
Invoke-Package 'upgrade' $package
Assert-Installed
Invoke-Package 'downgrade' $previous '/i' '' 1603
Invoke-Package 'uninstall' $package '/x'
foreach ($file in @($exe, $menu, $desktop, $startup)) {
    if (Test-Path $file) { throw "Uninstall left $file" }
}
if ((Get-Content -Raw $keep) -ne 'retain') { throw 'User data changed' }
if (([string][Environment]::GetEnvironmentVariable('Path', 'User')).TrimEnd(';') -ne ([string]$before).TrimEnd(';')) {
    throw 'User PATH was not restored'
}
