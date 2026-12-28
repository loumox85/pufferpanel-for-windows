<#
Installs a build of PufferPanel for Windows over the current one, and puts the current one back if the new one does not answer.

  update.ps1 -Install          first use, as administrator: installs the build next to this script, and lets the panel start the next updates
  update.ps1                   what the update button of the panel runs: installs the latest release. Nothing is installed without it
#>
param([switch]$Install)

$ErrorActionPreference = 'Stop'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$ProgressPreference = 'SilentlyContinue'

$repo = 'loumox85/pufferpanel-for-windows'
$serviceName = 'PufferPanel'
# only administrators can write here, which matters because the task runs as SYSTEM
$home_ = Join-Path $env:ProgramFiles 'PufferPanelUpdater'
$versionFile = Join-Path $home_ 'version.txt'

function Log($text) {
    $line = '{0:yyyy-MM-dd HH:mm:ss} {1}' -f (Get-Date), $text
    Write-Host $line
    Add-Content -Path (Join-Path $home_ 'update.log') -Value $line -Encoding UTF8
}

function Get-Panel {
    $service = Get-CimInstance Win32_Service -Filter "Name='$serviceName'"
    if (-not $service) { throw "The $serviceName service does not exist" }
    if ($service.PathName -notmatch '^\s*(?:"([^"]+)"|(\S+))') { throw "Unknown service path: $($service.PathName)" }
    $exe = if ($Matches[1]) { $Matches[1] } else { $Matches[2] }
    if ($service.PathName -notmatch '--workDir=?\s*"?([^"]+)') { throw 'The service has no --workDir' }
    $data = $Matches[1].Trim().TrimEnd('\')

    $port = 8080
    $config = Get-Content -Raw (Join-Path $data 'config.json') | ConvertFrom-Json
    if ("$($config.web.host)" -match ':(\d+)$') { $port = [int]$Matches[1] }
    [pscustomobject]@{ Exe = $exe; Data = $data; Port = $port; ProcessId = $service.ProcessId; State = $service.State }
}

function Get-RunningCount($panel) {
    if ($panel.State -ne 'Running') { return 0 }
    @(Get-CimInstance Win32_Process -Filter "ParentProcessId=$($panel.ProcessId)" | Where-Object Name -ne 'conhost.exe').Count
}

function Stop-Panel {
    # the servers get time to save, so this can take minutes
    $service = Get-Service $serviceName
    if ($service.Status -ne 'Stopped') {
        if ($service.Status -ne 'StopPending') { $service.Stop() }
        $service.WaitForStatus('Stopped', [TimeSpan]::FromMinutes(10))
    }
}

function Test-Panel($port) {
    for ($i = 0; $i -lt 30; $i++) {
        Start-Sleep -Seconds 2
        try {
            if ((Invoke-WebRequest -UseBasicParsing -TimeoutSec 5 "http://127.0.0.1:$port/").StatusCode -eq 200) { return $true }
        } catch { }
    }
    return $false
}

function Copy-State($from, $to) {
    Get-ChildItem -Path $from -File | Where-Object { $_.Name -like 'pufferpanel.db*' -or $_.Name -eq 'config.json' } | Copy-Item -Destination $to -Force
}

function Install-Build($newExe, $version) {
    $panel = Get-Panel
    $expected = (Get-Content -Raw "$newExe.sha256").Trim().Split(' ')[0]
    if ((Get-FileHash -Algorithm SHA256 $newExe).Hash -ne $expected) { throw 'The download is damaged' }

    $backup = Join-Path $home_ ('backup\{0:yyyyMMdd-HHmmss}' -f (Get-Date))
    New-Item -ItemType Directory -Force $backup, (Join-Path $backup 'servers') | Out-Null

    Log "Installing $version, backup in $backup"
    Stop-Panel
    try {
        Copy-Item $panel.Exe (Join-Path $backup 'pufferpanel.exe')
        Copy-State $panel.Data $backup
        Copy-Item (Join-Path $panel.Data 'servers\*.json') (Join-Path $backup 'servers')

        Copy-Item $newExe $panel.Exe -Force
        Start-Service $serviceName
        if (-not (Test-Panel $panel.Port)) { throw 'The panel does not answer' }
        Set-Content $versionFile $version
        Log "Version $version is running"
    } catch {
        Log "Failed: $_. Going back to the previous version"
        Stop-Panel
        if (Test-Path (Join-Path $backup 'pufferpanel.exe')) {
            Copy-Item (Join-Path $backup 'pufferpanel.exe') $panel.Exe -Force
        }
        if (Test-Path (Join-Path $backup 'config.json')) {
            # a leftover journal would be replayed on the restored database
            Remove-Item (Join-Path $panel.Data 'pufferpanel.db-*')
            Copy-State $backup $panel.Data
            Copy-Item (Join-Path $backup 'servers\*.json') (Join-Path $panel.Data 'servers') -Force
        }
        Start-Service $serviceName
        throw
    }
    Get-ChildItem (Join-Path $home_ 'backup') -Directory | Sort-Object Name -Descending | Select-Object -Skip 5 | Remove-Item -Recurse -Force
}

function Get-Latest {
    $release = Invoke-RestMethod "https://api.github.com/repos/$repo/releases/latest"
    $version = $release.tag_name -replace '^win-'
    if ((Test-Path $versionFile) -and (Get-Content -Raw $versionFile).Trim() -eq $version) { return }
    $folder = Join-Path $home_ 'download'
    Remove-Item $folder -Recurse -Force -ErrorAction SilentlyContinue
    New-Item -ItemType Directory $folder | Out-Null
    foreach ($name in 'pufferpanel.exe', 'pufferpanel.exe.sha256', 'update.ps1') {
        $asset = $release.assets | Where-Object name -eq $name
        Invoke-WebRequest -UseBasicParsing $asset.browser_download_url -OutFile (Join-Path $folder $name)
    }
    Install-Build (Join-Path $folder 'pufferpanel.exe') $version
    Copy-Item (Join-Path $folder 'update.ps1') (Join-Path $home_ 'update.ps1') -Force
}

# lets the account of the panel start the task, and nothing else: only administrators can change what it runs
function Grant-Start($taskName, $sid) {
    $scheduler = New-Object -ComObject Schedule.Service
    $scheduler.Connect()
    $task = $scheduler.GetFolder('\').GetTask($taskName)
    $task.SetSecurityDescriptor("O:BAG:SYD:(A;;FA;;;SY)(A;;FA;;;BA)(A;;GRGX;;;$sid)", 0)
}

function Get-PanelSid {
    $account = (Get-CimInstance Win32_Service -Filter "Name='$serviceName'").StartName
    if ($account -eq 'LocalSystem') { return 'SY' }
    ([Security.Principal.NTAccount]($account -replace '^\.\\', "$env:COMPUTERNAME\")).Translate([Security.Principal.SecurityIdentifier]).Value
}

if ($Install) {
    $admin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
    if (-not $admin) { throw 'Run this as administrator' }
    New-Item -ItemType Directory -Force $home_ | Out-Null
    # our builds let the servers save before they stop, the older ones do not
    if (-not (Test-Path $versionFile) -and (Get-RunningCount (Get-Panel)) -gt 0) { throw 'Stop the servers in the panel first' }

    $version = (Get-Content -Raw (Join-Path $PSScriptRoot 'version.txt')).Trim()
    Install-Build (Join-Path $PSScriptRoot 'pufferpanel.exe') $version

    # when the PC shuts down, Windows only waits 10 seconds unless told otherwise: the servers need more to save
    New-ItemProperty "HKLM:\SYSTEM\CurrentControlSet\Services\$serviceName" -Name PreshutdownTimeout -PropertyType DWord -Value 300000 -Force | Out-Null

    $script = Join-Path $home_ 'update.ps1'
    Copy-Item $PSCommandPath $script -Force
    $action = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument "-NoProfile -ExecutionPolicy Bypass -File `"$script`""
    $settings = New-ScheduledTaskSettingsSet -ExecutionTimeLimit (New-TimeSpan -Hours 1)
    Register-ScheduledTask -TaskName 'PufferPanel update' -Action $action -Settings $settings -User 'SYSTEM' -RunLevel Highest -Force | Out-Null
    Grant-Start 'PufferPanel update' (Get-PanelSid)
    Log 'The panel can now be updated from its own page'
} else {
    try { Get-Latest } catch { Log "Error: $_"; exit 1 }
}
