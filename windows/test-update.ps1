# Tries update.ps1 for real on the build machine: a first install, a server which comes back, a delayed update and a broken build
param([Parameter(Mandatory)][string]$Build)

$ErrorActionPreference = 'Stop'
if (-not $env:CI) { throw 'This replaces the PufferPanel service, so it only runs on the build machine' }

$exe = 'C:\TestPanel\pufferpanel.exe'
$data = 'C:\TestPanel\data'
$package = 'C:\TestPanel\package'
$home_ = Join-Path $env:ProgramFiles 'PufferPanelUpdater'

function Assert($condition, $text) {
    if (-not $condition) { throw "FAILED: $text" }
    Write-Host "ok: $text"
}

function Get-Servers {
    $id = (Get-CimInstance Win32_Service -Filter "Name='PufferPanel'").ProcessId
    @(Get-CimInstance Win32_Process -Filter "ParentProcessId=$id" | Where-Object Name -eq 'ping.exe').Count
}

function Wait-Servers($count) {
    for ($i = 0; $i -lt 30 -and (Get-Servers) -ne $count; $i++) { Start-Sleep -Seconds 1 }
    (Get-Servers) -eq $count
}

function Add-Server($id, $autostart) {
    New-Item -ItemType Directory -Force "$data\servers\$id" | Out-Null
    $server = @{
        id = $id; type = 'test'; display = $id; data = @{}; install = @(); uninstall = @()
        run = @{ command = 'ping -t 127.0.0.1'; stopCode = 2; autostart = $autostart; autorecover = $false; autorestart = $false }
        environment = @{ type = 'host' }
    }
    [IO.File]::WriteAllText("$data\servers\$id.json", ($server | ConvertTo-Json -Depth 5))
}

New-Item -ItemType Directory -Force "$data\servers", $package | Out-Null
Copy-Item "$Build\*" $package
Copy-Item "$Build\pufferpanel.exe" $exe
# a few more bytes at the end, to tell the old build from the new one
[IO.File]::AppendAllText($exe, 'old')
$new = (Get-FileHash "$package\pufferpanel.exe").Hash
$config = @{
    web = @{ host = '127.0.0.1:18080' }
    daemon = @{ data = @{ root = $data; servers = "$data\servers" }; sftp = @{ host = '127.0.0.1:15657' } }
}
[IO.File]::WriteAllText("$data\config.json", ($config | ConvertTo-Json -Depth 5))
New-Service PufferPanel -BinaryPathName "$exe runService --workDir=`"$data\\`"" | Out-Null
Start-Service PufferPanel

& "$package\update.ps1" -Install
Assert ((Get-FileHash $exe).Hash -eq $new) 'the new build is in place'
Assert ((Get-Service PufferPanel).Status -eq 'Running') 'the service runs'
Assert (Get-ScheduledTask 'PufferPanel update') 'the nightly task exists'
Assert (Get-ChildItem "$home_\backup\*\pufferpanel.db") 'the database is in the backup'

Add-Server 'aaaaaaaa' $true
Restart-Service PufferPanel
Assert (Wait-Servers 1) 'a server with auto start runs'

# the installed copy defines the functions once its own work is cut off, which leaves the download out of the test
$functions = (Get-Content -Raw "$home_\update.ps1") -replace '(?s)\r?\nif \(\$Install\) \{.*$'
. ([scriptblock]::Create($functions))
Assert ((Get-RunningCount (Get-Panel)) -le (Get-AutoStartCount (Get-Panel))) 'it does not delay an update'
Install-Build "$package\pufferpanel.exe" 'test-2'
Assert (Wait-Servers 1) 'the server is back after an update'

Add-Server 'aaaaaaaa' $false
Assert ((Get-RunningCount (Get-Panel)) -gt (Get-AutoStartCount (Get-Panel))) 'a server started by hand delays an update'
Add-Server 'aaaaaaaa' $true

$broken = 'C:\TestPanel\broken.exe'
Copy-Item "$env:SystemRoot\System32\where.exe" $broken
Set-Content "$broken.sha256" (Get-FileHash $broken).Hash
$failed = $false
try { Install-Build $broken 'broken' } catch { $failed = $true }
Assert $failed 'a broken build is reported'
Assert ((Get-FileHash $exe).Hash -eq $new) 'the previous build is back'
Assert (Test-Panel 18080) 'the panel answers again'
Assert (Wait-Servers 1) 'the server is back after a broken build'
Assert ((Get-Content -Raw "$home_\version.txt").Trim() -eq 'test-2') 'the version did not change'
Set-Content "$broken.sha256" ('0' * 64)
$failed = $false
try { Install-Build $broken 'damaged' } catch { $failed = $true }
Assert ($failed -and (Get-Service PufferPanel).Status -eq 'Running') 'a damaged download is refused without stopping the panel'
